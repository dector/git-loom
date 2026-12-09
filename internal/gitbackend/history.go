package gitbackend

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/dector/git-loom/internal/history"
)

const batchSize = 200

// History walks Git commits in batches. Close does not wait for object reads.
type History struct {
	mu          sync.Mutex
	repo        *git.Repository
	initialized bool
	closed      atomic.Bool
	queue       commitQueue
	seen        map[plumbing.Hash]bool
	shallow     map[plumbing.Hash]bool
	refs        map[plumbing.Hash][]string
	remoteKnown map[plumbing.Hash]bool
	branchTips  map[plumbing.Hash]bool
	lanes       []plumbing.Hash
	head        plumbing.Hash
}

func NewHistory(repo *git.Repository) *History {
	return &History{repo: repo}
}

func (h *History) Close() {
	h.closed.Store(true)
}

func (h *History) stopped(ctx context.Context) bool {
	return h.closed.Load() || ctx.Err() != nil
}

func (h *History) init(ctx context.Context) error {
	h.seen = make(map[plumbing.Hash]bool)
	h.refs = make(map[plumbing.Hash][]string)
	h.branchTips = make(map[plumbing.Hash]bool)
	h.shallow = make(map[plumbing.Hash]bool)
	boundaries, err := h.repo.Storer.Shallow()
	if err != nil {
		return err
	}
	for _, hash := range boundaries {
		h.shallow[hash] = true
	}
	if err := h.readRemoteCommits(ctx); err != nil {
		return err
	}
	if h.stopped(ctx) {
		return nil
	}
	tips := make(map[plumbing.Hash]bool)
	branches, err := h.repo.Branches()
	if err != nil {
		return err
	}
	defer branches.Close()
	if err := branches.ForEach(func(ref *plumbing.Reference) error {
		if h.stopped(ctx) {
			return storer.ErrStop
		}
		tips[ref.Hash()] = true
		h.branchTips[ref.Hash()] = true
		h.refs[ref.Hash()] = append(h.refs[ref.Hash()], ref.Name().Short())
		return nil
	}); err != nil {
		return err
	}
	if h.stopped(ctx) {
		return nil
	}
	head, err := h.repo.Head()
	if err == nil {
		h.head = head.Hash()
		tips[head.Hash()] = true
		h.refs[head.Hash()] = append(h.refs[head.Hash()], "HEAD")
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return err
	}
	for hash := range tips {
		if h.stopped(ctx) {
			return nil
		}
		commit, err := h.repo.CommitObject(hash)
		if err != nil {
			return err
		}
		heap.Push(&h.queue, commit)
	}
	h.initialized = true
	return nil
}

// Remote-tracking refs are a local snapshot; this never contacts a remote.
func (h *History) readRemoteCommits(ctx context.Context) error {
	h.remoteKnown = make(map[plumbing.Hash]bool)
	refs, err := h.repo.References()
	if err != nil {
		return err
	}
	defer refs.Close()
	var pending []plumbing.Hash
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if h.stopped(ctx) {
			return storer.ErrStop
		}
		if ref.Name().IsRemote() && ref.Type() == plumbing.HashReference {
			h.branchTips[ref.Hash()] = true
			h.refs[ref.Hash()] = append(h.refs[ref.Hash()], ref.Name().Short())
			pending = append(pending, ref.Hash())
		}
		return nil
	}); err != nil {
		return err
	}
	for len(pending) > 0 {
		if h.stopped(ctx) {
			return nil
		}
		hash := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if h.remoteKnown[hash] {
			continue
		}
		commit, err := h.repo.CommitObject(hash)
		if err != nil {
			return fmt.Errorf("read cached remote commit: %w", err)
		}
		h.remoteKnown[hash] = true
		if !h.shallow[hash] {
			pending = append(pending, commit.ParentHashes...)
		}
	}
	return nil
}

func (h *History) next(ctx context.Context) (*object.Commit, error) {
	for len(h.queue) > 0 && !h.stopped(ctx) {
		commit := heap.Pop(&h.queue).(*object.Commit)
		if h.seen[commit.Hash] {
			continue
		}
		// A shallow boundary is a visible root: its parents are intentionally
		// absent from the object store and must not extend graph lanes.
		if h.shallow[commit.Hash] {
			commit.ParentHashes = nil
		}
		// Load only the immediate parents, never the entire history up front.
		for _, hash := range commit.ParentHashes {
			if h.stopped(ctx) {
				return nil, io.EOF
			}
			if h.seen[hash] {
				continue
			}
			parent, err := h.repo.CommitObject(hash)
			if err != nil {
				return nil, err
			}
			heap.Push(&h.queue, parent)
		}
		h.seen[commit.Hash] = true
		return commit, nil
	}
	return nil, io.EOF
}

func (h *History) Next(ctx context.Context) (history.Page, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	defer func() {
		if h.closed.Load() {
			h.queue = nil
		}
	}()
	if h.stopped(ctx) {
		h.Close()
		return history.Page{Done: true}, ctx.Err()
	}
	if !h.initialized {
		if err := h.init(ctx); err != nil {
			h.Close()
			return history.Page{Done: true}, err
		}
	}
	var page history.Page
	for range batchSize {
		if h.stopped(ctx) {
			break
		}
		commit, err := h.next(ctx)
		if errors.Is(err, io.EOF) {
			h.Close()
			break
		}
		if err != nil {
			h.Close()
			page.Done = true
			return page, err
		}
		if h.stopped(ctx) {
			break
		}
		graph, links := h.graph(commit)
		page.Commits = append(page.Commits, history.Commit{
			ID: commit.Hash.String(), Refs: h.refs[commit.Hash],
			Message: commit.Message, When: commit.Committer.When,
			Graph: graph, Links: links, IsHead: commit.Hash == h.head,
			LocalOnly: !h.remoteKnown[commit.Hash], IsBranchTip: h.branchTips[commit.Hash],
		})
	}
	if err := ctx.Err(); err != nil {
		h.Close()
		return history.Page{Done: true}, err
	}
	page.Done = h.closed.Load()
	return page, nil
}

// A node occupies a lane; the following row connects each lane to its next
// node. '+' and '-' expose forks/joins rather than inventing a linear history.
// Clock-skewed parents already printed above are explicitly labelled.
func (h *History) graph(commit *object.Commit) (string, string) {
	lane := hashIndex(h.lanes, commit.Hash)
	if lane < 0 {
		lane = len(h.lanes)
		h.lanes = append(h.lanes, commit.Hash)
	}
	old := h.lanes
	nodes := make([]byte, len(old)*2-1)
	for i := range nodes {
		nodes[i] = ' '
	}
	for i := range old {
		nodes[i*2] = '|'
	}
	nodes[lane*2] = '*'
	next := append([]plumbing.Hash(nil), old[:lane]...)
	var above []string
	for _, parent := range commit.ParentHashes {
		if h.seen[parent] {
			above = append(above, parent.String()[:6])
		} else if hashIndex(next, parent) < 0 && hashIndex(old[lane+1:], parent) < 0 {
			next = append(next, parent)
		}
	}
	next = append(next, old[lane+1:]...)
	links := make([]byte, max(len(old), len(next))*2-1)
	for i := range links {
		links[i] = ' '
	}
	connect := func(from, to int) {
		a, b := from*2, to*2
		if a == b {
			if links[a] == ' ' {
				links[a] = '|'
			} else if links[a] != '|' {
				links[a] = '+'
			}
			return
		}
		for i := min(a, b); i <= max(a, b); i++ {
			if i == a || i == b || links[i] == '|' || links[i] == '+' {
				links[i] = '+'
			} else {
				links[i] = '-'
			}
		}
	}
	for i, hash := range old {
		if i != lane {
			connect(i, hashIndex(next, hash))
		}
	}
	for _, parent := range commit.ParentHashes {
		if to := hashIndex(next, parent); to >= 0 {
			connect(lane, to)
		}
	}
	h.lanes = next
	linkText := strings.TrimRight(string(links), " ")
	if len(above) > 0 {
		linkText += " [parent above: " + strings.Join(above, ",") + "]"
	}
	return string(nodes), linkText
}

func hashIndex(hashes []plumbing.Hash, hash plumbing.Hash) int {
	for i, candidate := range hashes {
		if candidate == hash {
			return i
		}
	}
	return -1
}

// This is a lazy newest-frontier traversal, not a strict topological sort.
// The hash tie-break keeps equal timestamps deterministic.
type commitQueue []*object.Commit

func (q commitQueue) Len() int { return len(q) }
func (q commitQueue) Less(i, j int) bool {
	if q[i].Committer.When.Equal(q[j].Committer.When) {
		return q[i].Hash.String() < q[j].Hash.String()
	}
	return q[i].Committer.When.After(q[j].Committer.When)
}
func (q commitQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *commitQueue) Push(v any)   { *q = append(*q, v.(*object.Commit)) }
func (q *commitQueue) Pop() any {
	last := len(*q) - 1
	v := (*q)[last]
	(*q)[last] = nil
	*q = (*q)[:last]
	return v
}
