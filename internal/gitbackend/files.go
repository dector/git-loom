package gitbackend

import (
	"context"
	"errors"
	"io/fs"
	"sync"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/utils/merkletrie"

	"github.com/dector/git-loom/pkg/vcp"
)

type FileReader struct {
	repo *git.Repository
	mu   sync.Mutex // go-git initializes its object storage lazily.
}

func NewFileReader(repo *git.Repository) *FileReader {
	return &FileReader{repo: repo}
}

func (r *FileReader) ChangedFiles(ctx context.Context, revision string) ([]vcp.FileChange, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var files []vcp.FileChange
	var err error
	if revision == "" {
		files, err = workingFiles(ctx, r.repo)
	} else {
		files, err = commitFiles(ctx, r.repo, revision)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return files, err
}

func commitFiles(ctx context.Context, repo *git.Repository, revision string) ([]vcp.FileChange, error) {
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
	var files []vcp.FileChange
	for _, change := range changes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		action, err := change.Action()
		if err != nil {
			return nil, err
		}
		file := vcp.FileChange{Path: change.To.Name, Kind: vcp.Modified}
		switch action {
		case merkletrie.Insert:
			file.Kind = vcp.Added
		case merkletrie.Delete:
			file.Path, file.Kind = change.From.Name, vcp.Deleted
		}
		files = append(files, file)
	}
	return files, nil
}

func workingFiles(ctx context.Context, repo *git.Repository) ([]vcp.FileChange, error) {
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
	// StatusWithOptions has no context support. Check again after the scan.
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
	var files []vcp.FileChange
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
		kind := vcp.Modified
		switch {
		case !existed && !exists:
			continue
		case !existed:
			kind = vcp.Added
		case !exists:
			kind = vcp.Deleted
		}
		files = append(files, vcp.FileChange{
			Path: path, Kind: kind,
			Staged: isStaged(state.Staging),
		})
	}
	return files, nil
}
