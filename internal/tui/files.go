package tui

import (
	"context"
	"errors"
	"io/fs"
	"sort"
	"strings"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	fdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/utils/merkletrie"
)

type fileChange struct {
	path, status string
	staged       bool
	stats        fileStats
}

type fileStats struct {
	added, removed      int
	binary, unavailable bool
	pending             bool
}

func patchStats(patch filePatch) fileStats {
	stats := fileStats{binary: patch.binary}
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
			stats.added += lines
		} else {
			stats.removed += lines
		}
	}
	return stats
}

type filesMsg struct {
	requestID uint64
	revision  string
	files     []fileChange
	processor *fileDiffProcessor
	err       error
}

type fileStatsMsg struct {
	requestID uint64
	revision  string
	stats     []fileStats
}

func readFiles(ctx context.Context, repo *git.Repository, revision string) filesMsg {
	if err := ctx.Err(); err != nil {
		return filesMsg{revision: revision, err: err}
	}
	result := readFileList(ctx, repo, revision)
	if result.err == nil {
		result.processor = newFileDiffProcessor(ctx, repo, revision, result.files)
		paths := make([]string, len(result.files))
		for i, file := range result.files {
			paths[i] = file.path
		}
		stats := result.processor.processBatch(paths)
		for i := range result.files {
			result.files[i].stats = stats[i]
		}
	}
	if err := ctx.Err(); err != nil {
		result.err = err
	}
	return result
}

func readFileList(ctx context.Context, repo *git.Repository, revision string) filesMsg {
	result := filesMsg{revision: revision}
	if err := ctx.Err(); err != nil {
		result.err = err
		return result
	}
	if revision == "" {
		result.files, result.err = workingFiles(ctx, repo)
	} else {
		result.files, result.err = commitFiles(ctx, repo, revision)
	}
	if err := ctx.Err(); err != nil {
		result.files, result.err = nil, err
	}
	if result.err != nil {
		return result
	}
	for i := range result.files {
		result.files[i].stats.pending = true
	}
	sort.Slice(result.files, func(i, j int) bool { return result.files[i].path < result.files[j].path })
	return result
}

func commitFiles(ctx context.Context, repo *git.Repository, revision string) ([]fileChange, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(revision))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var parentTree *object.Tree
	if commit.NumParents() > 0 {
		parent, err := commit.Parent(0)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		parentTree, err = parent.Tree()
		if err != nil {
			return nil, err
		}
	}
	changes, err := object.DiffTreeContext(ctx, parentTree, tree)
	if err != nil {
		return nil, err
	}
	var files []fileChange
	for _, change := range changes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		action, err := change.Action()
		if err != nil {
			return nil, err
		}
		file := fileChange{path: change.To.Name, status: "M"}
		switch action {
		case merkletrie.Insert:
			file.status = "A"
		case merkletrie.Delete:
			file.path, file.status = change.From.Name, "D"
		}
		files = append(files, file)
	}
	return files, nil
}

func workingFiles(ctx context.Context, repo *git.Repository) ([]fileChange, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// StatusWithOptions has no context support. Stop before further work if
	// the selection changed while the status scan was running.
	status, err := worktree.StatusWithOptions(git.StatusOptions{Strategy: git.Preload})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var headTree *object.Tree
	head, err := repo.Head()
	if err == nil {
		commit, err := repo.CommitObject(head.Hash())
		if err != nil {
			return nil, err
		}
		headTree, err = commit.Tree()
		if err != nil {
			return nil, err
		}
	} else if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, err
	}
	var files []fileChange
	for path, state := range status {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if state.Staging == git.Unmodified && state.Worktree == git.Unmodified {
			continue
		}
		existed := false
		if headTree != nil {
			_, err := headTree.FindEntry(path)
			if err == nil {
				existed = true
			} else if !errors.Is(err, object.ErrEntryNotFound) && !errors.Is(err, object.ErrDirectoryNotFound) {
				return nil, err
			}
		}
		_, err := worktree.Filesystem.Lstat(path)
		exists := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		code := "M"
		switch {
		case !existed && !exists:
			continue
		case !existed:
			code = "A"
		case !exists:
			code = "D"
		}
		files = append(files, fileChange{path: path, status: code, staged: state.Staging != git.Unmodified && state.Staging != git.Untracked})
	}
	return files, nil
}
