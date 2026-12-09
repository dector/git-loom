package gitbackend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/go-git/go-billy/v5"
	git "github.com/go-git/go-git/v5"

	"github.com/dector/git-loom/internal/repository"
)

const commitDraftPath = "gitloom/commit-message"

type localCommitter struct {
	repo *git.Repository
}

func (c localCommitter) Files(ctx context.Context) ([]repository.CommitFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	worktree, err := c.repo.Worktree()
	if err != nil {
		return nil, err
	}
	status, err := worktree.StatusWithOptions(git.StatusOptions{Strategy: git.Preload})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	files := make([]repository.CommitFile, 0, len(status))
	for path, state := range status {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		files = append(files, repository.CommitFile{
			Path:     path,
			Staged:   isStaged(state.Staging),
			Unstaged: state.Worktree != git.Unmodified,
			// Match go-git's CommitOptions.All: only modified/deleted files.
			AutoStage: state.Worktree == git.Modified || state.Worktree == git.Deleted,
		})
	}
	return files, nil
}

func (c localCommitter) Commit(text string, all bool) (string, error) {
	worktree, err := c.repo.Worktree()
	if err != nil {
		return "", err
	}
	// The embedded commit API does not finish multi-step Git operations.
	// Leave their parent/state bookkeeping to Git rather than losing it.
	fs, err := draftFilesystem(c.repo)
	if err != nil {
		return "", err
	}
	for _, path := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer"} {
		if _, err := fs.Stat(path); err == nil {
			return "", fmt.Errorf("finish the active merge, rebase, or cherry-pick with Git before committing here")
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	// Never let an unresolved index turn into an accidental merge commit.
	idx, err := c.repo.Storer.Index()
	if err != nil {
		return "", err
	}
	for _, entry := range idx.Entries {
		if entry.Stage != 0 {
			return "", fmt.Errorf("resolve conflicts before committing")
		}
	}
	hash, err := worktree.Commit(text, &git.CommitOptions{All: all})
	if err != nil {
		return "", err
	}
	return hash.String(), nil
}

func draftFilesystem(repo *git.Repository) (billy.Filesystem, error) {
	storage, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		return nil, fmt.Errorf("repository has no draft filesystem")
	}
	return storage.Filesystem(), nil
}

func (c localCommitter) ReadDraft() (string, error) {
	fs, err := draftFilesystem(c.repo)
	if err != nil {
		return "", err
	}
	file, err := fs.Open(commitDraftPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	return string(data), err
}

func (c localCommitter) SaveDraft(text string) error {
	fs, err := draftFilesystem(c.repo)
	if err != nil {
		return err
	}
	if text == "" {
		err = fs.Remove(commitDraftPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err = fs.MkdirAll("gitloom", 0700); err != nil {
		return err
	}
	// Rename a complete file so an interrupted save cannot truncate the draft.
	file, err := fs.TempFile("gitloom", "commit-message-")
	if err != nil {
		return err
	}
	name := file.Name()
	defer fs.Remove(name)
	_, writeErr := file.Write([]byte(text))
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return fs.Rename(name, commitDraftPath)
}
