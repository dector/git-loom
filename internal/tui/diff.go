package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	fdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	linediff "github.com/go-git/go-git/v5/utils/diff"
)

const maxDiffBytes = 2 * 1024 * 1024

var errDiffTooLarge = errors.New("file is too large to display a diff (2 MiB limit)")

type diffMsg struct {
	requestID uint64
	text      string
	err       error
}

type diffFile struct {
	path, content string
	mode          filemode.FileMode
	hash          plumbing.Hash
}

func (f *diffFile) Path() string            { return f.path }
func (f *diffFile) Mode() filemode.FileMode { return f.mode }
func (f *diffFile) Hash() plumbing.Hash     { return f.hash }

type diffChunk struct {
	text string
	op   fdiff.Operation
}

func (c diffChunk) Content() string       { return c.text }
func (c diffChunk) Type() fdiff.Operation { return c.op }

type filePatch struct {
	from, to *diffFile
	chunks   []fdiff.Chunk
	binary   bool
}

func (p filePatch) Files() (fdiff.File, fdiff.File) {
	// A typed nil pointer inside an interface is not nil.
	var from, to fdiff.File
	if p.from != nil {
		from = p.from
	}
	if p.to != nil {
		to = p.to
	}
	return from, to
}
func (p filePatch) Chunks() []fdiff.Chunk          { return p.chunks }
func (p filePatch) IsBinary() bool                 { return p.binary }
func (p filePatch) FilePatches() []fdiff.FilePatch { return []fdiff.FilePatch{p} }
func (p filePatch) Message() string                { return "" }

const fileDiffWorkers = 4

// A processor belongs to one displayed file-list generation. Its entries are
// fixed at construction, so concurrent stats/preview commands can share them.
// Only that batch is retained; navigation and refresh replace the processor.
// Keep the formatted result, not the source contents and diff chunks as well.
type fileDiffProcessor struct {
	ctx      context.Context
	cancel   context.CancelFunc
	repo     *git.Repository
	revision string
	files    map[string]*processedFileDiff
	slots    chan struct{}
}

type processedFileDiff struct {
	once    sync.Once
	stats   fileStats
	preview diffMsg
}

func newFileDiffProcessor(ctx context.Context, repo *git.Repository, revision string, files []fileChange) *fileDiffProcessor {
	ctx, cancel := context.WithCancel(ctx)
	processor := &fileDiffProcessor{ctx: ctx, cancel: cancel, repo: repo, revision: revision, files: make(map[string]*processedFileDiff, len(files)), slots: make(chan struct{}, fileDiffWorkers)}
	for _, file := range files {
		processor.files[file.path] = &processedFileDiff{}
	}
	return processor
}

func (p *fileDiffProcessor) process(path string) (fileStats, diffMsg) {
	if err := p.ctx.Err(); err != nil {
		return fileStats{unavailable: true}, diffMsg{err: err}
	}
	entry := p.files[path]
	if entry == nil {
		return fileStats{unavailable: true}, diffMsg{err: errors.New("file is not in the current file list")}
	}
	entry.once.Do(func() {
		// Preview requests share the same concurrency limit as batch workers.
		select {
		case p.slots <- struct{}{}:
			defer func() { <-p.slots }()
			entry.stats, entry.preview = processFileDiff(p.ctx, p.repo, p.revision, path)
		case <-p.ctx.Done():
			entry.stats, entry.preview = fileStats{unavailable: true}, diffMsg{err: p.ctx.Err()}
		}
	})
	return entry.stats, entry.preview
}

// Each worker writes a separate result index. Return only after all workers
// finish so callers never observe a partially updated stats slice.
func (p *fileDiffProcessor) processBatch(paths []string) []fileStats {
	stats := make([]fileStats, len(paths))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(fileDiffWorkers, len(paths)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				if p.ctx.Err() != nil {
					return
				}
				stats[i], _ = p.process(paths[i])
			}
		}()
	}
feed:
	for i := range paths {
		select {
		case jobs <- i:
		case <-p.ctx.Done():
			break feed
		}
	}
	close(jobs)
	workers.Wait()
	return stats
}

func processFileDiff(ctx context.Context, repo *git.Repository, revision, path string) (fileStats, diffMsg) {
	cancelled := func(err error) (fileStats, diffMsg) {
		return fileStats{unavailable: true}, diffMsg{err: err}
	}
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	from, to, err := diffFiles(ctx, repo, revision, path)
	if err != nil {
		return cancelled(err)
	}
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	// linediff has no context support. Let an in-flight call finish, but do
	// not start stats/formatting or another file after cancellation.
	patch := makeFilePatch(from, to)
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	stats := patchStats(patch)
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	if from == nil && to == nil {
		return stats, diffMsg{text: "No changes"}
	}
	preview := formatFilePatch(patch)
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	return stats, preview
}

func formatFilePatch(patch filePatch) diffMsg {
	var output strings.Builder
	if err := fdiff.NewUnifiedEncoder(&output, 3).Encode(patch); err != nil {
		return diffMsg{err: err}
	}
	text := cleanMessage(output.String())
	if text == "" {
		text = "No changes"
	}
	return diffMsg{text: text}
}

func makeFilePatch(from, to *diffFile) filePatch {
	patch := filePatch{from: from, to: to}
	oldText, newText := "", ""
	if from != nil {
		oldText = from.content
	}
	if to != nil {
		newText = to.content
	}
	patch.binary = strings.ContainsRune(oldText, '\x00') || strings.ContainsRune(newText, '\x00')
	if !patch.binary {
		for _, change := range linediff.DoWithTimeout(oldText, newText, time.Second) {
			op := fdiff.Equal
			// go-diff operations: delete=-1, equal=0, insert=1.
			if change.Type < 0 {
				op = fdiff.Delete
			} else if change.Type > 0 {
				op = fdiff.Add
			}
			patch.chunks = append(patch.chunks, diffChunk{text: change.Text, op: op})
		}
	}
	return patch
}

func diffFiles(ctx context.Context, repo *git.Repository, revision, path string) (*diffFile, *diffFile, error) {
	var before, after *object.Tree
	if revision != "" {
		commit, err := repo.CommitObject(plumbing.NewHash(revision))
		if err != nil {
			return nil, nil, err
		}
		after, err = commit.Tree()
		if err != nil {
			return nil, nil, err
		}
		if commit.NumParents() > 0 {
			parent, err := commit.Parent(0)
			if err != nil {
				return nil, nil, err
			}
			before, err = parent.Tree()
			if err != nil {
				return nil, nil, err
			}
		}
	} else {
		head, err := repo.Head()
		if err == nil {
			commit, err := repo.CommitObject(head.Hash())
			if err != nil {
				return nil, nil, err
			}
			before, err = commit.Tree()
			if err != nil {
				return nil, nil, err
			}
		} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return nil, nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	from, err := treeDiffFile(before, path)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var to *diffFile
	if revision != "" {
		to, err = treeDiffFile(after, path)
	} else {
		to, err = workingDiffFile(repo, path)
	}
	return from, to, err
}

func treeDiffFile(tree *object.Tree, path string) (*diffFile, error) {
	if tree == nil {
		return nil, nil
	}
	entry, err := tree.FindEntry(path)
	if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	result := &diffFile{path: path, mode: entry.Mode, hash: entry.Hash}
	if entry.Mode == filemode.Submodule {
		result.content = "Subproject commit " + entry.Hash.String() + "\n"
		return result, nil
	}
	file, err := tree.File(path)
	if err != nil {
		return nil, err
	}
	if file.Size > maxDiffBytes {
		return nil, errDiffTooLarge
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	content, err := io.ReadAll(io.LimitReader(reader, maxDiffBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxDiffBytes {
		return nil, errDiffTooLarge
	}
	result.content = string(content)
	return result, nil
}

func workingDiffFile(repo *git.Repository, path string) (*diffFile, error) {
	worktree, err := repo.Worktree()
	if err != nil {
		return nil, err
	}
	info, err := worktree.Filesystem.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	mode, err := filemode.NewFromOSFileMode(info.Mode())
	if err != nil {
		return nil, err
	}
	result := &diffFile{path: path, mode: mode}
	if info.Mode()&fs.ModeSymlink != 0 {
		result.content, err = worktree.Filesystem.Readlink(path)
	} else {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("diff is unavailable for this file type")
		}
		if info.Size() > maxDiffBytes {
			return nil, errDiffTooLarge
		}
		file, err := worktree.Filesystem.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		content, readErr := io.ReadAll(io.LimitReader(file, maxDiffBytes+1))
		if readErr != nil {
			return nil, readErr
		}
		if len(content) > maxDiffBytes {
			return nil, errDiffTooLarge
		}
		result.content = string(content)
	}
	if err != nil {
		return nil, err
	}
	result.hash = plumbing.ComputeHash(plumbing.BlobObject, []byte(result.content))
	return result, nil
}
