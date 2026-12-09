package tui

import (
	"container/heap"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"gitloom/internal/gitbackend"
	"gitloom/pkg/vcp"
)

const batchSize = 200

type repository struct {
	name, revision string
	history        *history
	files          vcp.FileReader
}

func openLocalRepo(path string) (repository, error) {
	if path == "" {
		return repository{}, errors.New("local Git repository path is empty")
	}
	directory, err := filepath.Abs(path)
	if err != nil {
		return repository{}, fmt.Errorf("resolve Git repository path: %w", err)
	}
	r, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{
		DetectDotGit: true, EnableDotGitCommonDir: true,
	})
	if err != nil {
		return repository{}, fmt.Errorf("find Git repository: %w", err)
	}
	if _, err := r.Worktree(); err != nil {
		return repository{}, fmt.Errorf("read Git worktree: %w", err)
	}
	head, err := r.Reference(plumbing.HEAD, false)
	if err != nil {
		return repository{}, fmt.Errorf("read Git HEAD: %w", err)
	}
	revision := head.Hash().String()[:6]
	if head.Type() == plumbing.SymbolicReference {
		revision = head.Target().Short()
	}
	return repository{
		name: directory, revision: revision,
		history: &history{repo: r},
		files:   gitbackend.NewFileReader(r),
	}, nil
}

type logEntry struct {
	hash, subject     string
	refs              []string
	fullHash, message string
	when              time.Time
	graph, links      string
	isHead, localOnly bool
	isBranchTip       bool
}

type batchMsg struct {
	source  *history
	entries []logEntry
	done    bool
	err     error
}

// The command owns the walker. Batches are serialized; cancellation never
// waits for object reads. No mutable walker state is read by the UI.
type history struct {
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

func (h *history) close() {
	h.closed.Store(true)
}

func (h *history) init() error {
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
	if err := h.readRemoteCommits(); err != nil {
		return err
	}
	tips := make(map[plumbing.Hash]bool)
	branches, err := h.repo.Branches()
	if err != nil {
		return err
	}
	defer branches.Close()
	if err := branches.ForEach(func(ref *plumbing.Reference) error {
		tips[ref.Hash()] = true
		h.branchTips[ref.Hash()] = true
		h.refs[ref.Hash()] = append(h.refs[ref.Hash()], cleanText(ref.Name().Short()))
		return nil
	}); err != nil {
		return err
	}
	head, err := h.repo.Head()
	if err == nil {
		h.head = head.Hash()
		tips[head.Hash()] = true
		h.refs[head.Hash()] = append(h.refs[head.Hash()], "HEAD")
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return err
	}
	for hash := range h.refs {
		sort.Strings(h.refs[hash])
	}
	for hash := range tips {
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
func (h *history) readRemoteCommits() error {
	h.remoteKnown = make(map[plumbing.Hash]bool)
	refs, err := h.repo.References()
	if err != nil {
		return err
	}
	defer refs.Close()
	var pending []plumbing.Hash
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Name().IsRemote() && ref.Type() == plumbing.HashReference {
			h.branchTips[ref.Hash()] = true
			h.refs[ref.Hash()] = append(h.refs[ref.Hash()], cleanText(ref.Name().Short()))
			pending = append(pending, ref.Hash())
		}
		return nil
	}); err != nil {
		return err
	}
	for len(pending) > 0 {
		if h.closed.Load() {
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

func (h *history) next() (*object.Commit, error) {
	for len(h.queue) > 0 {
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

func (h *history) batch() batchMsg {
	h.mu.Lock()
	defer h.mu.Unlock()
	defer func() {
		if h.closed.Load() {
			h.queue = nil
		}
	}()
	result := batchMsg{}
	if h.closed.Load() {
		result.done = true
		return result
	}
	if !h.initialized {
		if err := h.init(); err != nil {
			h.closed.Store(true)
			return batchMsg{done: true, err: err}
		}
	}
	for range batchSize {
		if h.closed.Load() {
			result.done = true
			break
		}
		commit, err := h.next()
		if err != nil {
			result.done = true
			if !errors.Is(err, io.EOF) {
				result.err = err
			}
			h.closed.Store(true)
			h.queue = nil
			break
		}
		graph, links := h.graph(commit)
		subject, _, _ := strings.Cut(commit.Message, "\n")
		result.entries = append(result.entries, logEntry{
			hash: commit.Hash.String()[:6], refs: h.refs[commit.Hash],
			subject: cleanText(subject), when: commit.Committer.When,
			fullHash: commit.Hash.String(), message: cleanMessage(commit.Message),
			graph: graph, links: links, isHead: commit.Hash == h.head,
			localOnly: !h.remoteKnown[commit.Hash], isBranchTip: h.branchTips[commit.Hash],
		})
	}
	return result
}

// A node occupies a lane; the following row connects each lane to its next
// node. '+' and '-' expose forks/joins rather than inventing a linear history.
// Clock-skewed parents already printed above are explicitly labelled.
func (h *history) graph(commit *object.Commit) (string, string) {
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

// Preserve message paragraphs, but sanitize each line before terminal rendering.
func cleanMessage(message string) string {
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = cleanText(lines[i])
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// Repository-controlled text must not introduce terminal escapes or extra rows.
func cleanText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}
