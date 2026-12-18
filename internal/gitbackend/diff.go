package gitbackend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	fdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	linediff "github.com/go-git/go-git/v5/utils/diff"

	"github.com/dector/git-loom/pkg/vcp"
)

const maxDiffBytes = 2 * 1024 * 1024

var errDiffTooLarge = errors.New("file is too large to display a diff (2 MiB limit)")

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

func (r *FileReader) DiffFile(ctx context.Context, revision, path string) (vcp.FileDiff, error) {
	if err := ctx.Err(); err != nil {
		return vcp.FileDiff{}, err
	}
	// Only the go-git reads need the lock. Diff computation can run in parallel.
	r.mu.Lock()
	from, to, err := diffFiles(ctx, r.repo, revision, path)
	r.mu.Unlock()
	if err != nil {
		return vcp.FileDiff{}, err
	}
	if err := ctx.Err(); err != nil {
		return vcp.FileDiff{}, err
	}
	if from == nil && to == nil {
		return vcp.FileDiff{}, nil
	}
	// linediff has no context support. Let it finish, but do not start
	// counting lines or encoding the patch after cancellation.
	patch := makeFilePatch(from, to)
	if err := ctx.Err(); err != nil {
		return vcp.FileDiff{}, err
	}
	added, removed := patchLineCounts(patch)
	if err := ctx.Err(); err != nil {
		return vcp.FileDiff{}, err
	}
	var output strings.Builder
	if err := fdiff.NewUnifiedEncoder(&output, 3).Encode(patch); err != nil {
		return vcp.FileDiff{}, err
	}
	if err := ctx.Err(); err != nil {
		return vcp.FileDiff{}, err
	}
	return vcp.FileDiff{Patch: output.String(), Added: added, Removed: removed, Binary: patch.binary}, nil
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

func patchLineCounts(patch filePatch) (added, removed int) {
	for _, chunk := range patch.chunks {
		if chunk.Type() == fdiff.Equal {
			continue
		}
		text := chunk.Content()
		lines := strings.Count(text, "\n")
		if text != "" && !strings.HasSuffix(text, "\n") {
			lines++
		}
		if chunk.Type() == fdiff.Add {
			added += lines
		} else {
			removed += lines
		}
	}
	return added, removed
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
