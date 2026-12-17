package gitbackend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/go-git/go-billy/v5"
	git "github.com/go-git/go-git/v5"

	"github.com/dector/git-loom/internal/repository"
)

const commitDraftPath = "gitloom/commit-message"

type localCommitter struct {
	repo *git.Repository
}

func (c localCommitter) Preview(ctx context.Context) repository.CommitPreview {
	files, filesErr := c.files(ctx)
	hooks, hooksErr := c.hookCount()
	return repository.CommitPreview{Files: files, FilesErr: filesErr, Hooks: hooks, HooksErr: hooksErr}
}

func (c localCommitter) files(ctx context.Context) ([]repository.CommitFile, error) {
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

func (c localCommitter) Commit(ctx context.Context, text string, all bool) (hash, output string, err error) {
	worktree, err := c.repo.Worktree()
	if err != nil {
		return "", "", err
	}
	fs, err := repositoryFilesystem(c.repo)
	if err != nil {
		return "", "", err
	}
	if err := c.checkCommitState(fs); err != nil {
		return "", "", err
	}
	hooks, err := c.findCommitHooks(worktree.Filesystem.Root(), fs)
	if err != nil {
		return "", "", fmt.Errorf("find commit hooks: %w", err)
	}
	var log bytes.Buffer
	defer func() { output = strings.TrimSpace(log.String()) }()
	if len(hooks.paths) != 0 {
		if all {
			// Prepare the index once so hooks see the intended changes and any
			// index edits they make are not overwritten by CommitOptions.All.
			if err := stageTrackedChanges(worktree); err != nil {
				return "", "", err
			}
			all = false
		}
		if err := hooks.run(ctx, &log, "pre-commit"); err != nil {
			return "", "", err
		}
		text, err = hooks.prepareMessage(ctx, &log, text)
		if err != nil {
			return "", "", err
		}
		if err := c.checkCommitState(fs); err != nil {
			return "", "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	id, err := worktree.Commit(text, &git.CommitOptions{All: all})
	if err != nil {
		return "", "", err
	}
	if err := hooks.run(ctx, &log, "post-commit"); err != nil {
		// HEAD already changed. Log the hook failure without inviting a retry.
		fmt.Fprintf(&log, "\nWarning: %v\n", err)
	}
	return id.String(), "", nil
}

func (c localCommitter) checkCommitState(fs billy.Filesystem) error {
	// The embedded commit API does not finish multi-step Git operations.
	for _, path := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer"} {
		if _, err := fs.Stat(path); err == nil {
			return fmt.Errorf("finish the active merge, rebase, or cherry-pick with Git before committing here")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	idx, err := c.repo.Storer.Index()
	if err != nil {
		return err
	}
	for _, entry := range idx.Entries {
		if entry.Stage != 0 {
			return fmt.Errorf("resolve conflicts before committing")
		}
	}
	return nil
}

func stageTrackedChanges(worktree *git.Worktree) error {
	status, err := worktree.Status()
	if err != nil {
		return err
	}
	for path, state := range status {
		if state.Worktree != git.Modified && state.Worktree != git.Deleted {
			continue
		}
		info, err := worktree.Filesystem.Lstat(path)
		if err == nil && info.IsDir() {
			return fmt.Errorf("cannot auto-stage %q: path is a directory", path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := worktree.AddWithOptions(&git.AddOptions{Path: path, SkipStatus: true}); err != nil {
			return fmt.Errorf("auto-stage %q: %w", path, err)
		}
	}
	return nil
}

func repositoryFilesystem(repo *git.Repository) (billy.Filesystem, error) {
	storage, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		return nil, fmt.Errorf("repository has no on-disk filesystem")
	}
	return storage.Filesystem(), nil
}

func (c localCommitter) ReadDraft() (string, error) {
	fs, err := repositoryFilesystem(c.repo)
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

// PrepareCommitDraft saves a draft without loading history or opening the TUI.
func PrepareCommitDraft(directory, text string, force bool) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("commit draft is empty")
	}
	repo, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{
		DetectDotGit: true, EnableDotGitCommonDir: true,
	})
	if err != nil {
		return fmt.Errorf("find Git repository: %w", err)
	}
	if _, err := repo.Worktree(); err != nil {
		return fmt.Errorf("read Git worktree: %w", err)
	}
	if err := (localCommitter{repo: repo}).saveDraft(text, force); err != nil {
		return fmt.Errorf("save commit draft: %w", err)
	}
	return nil
}

func (c localCommitter) SaveDraft(text string) error {
	return c.saveDraft(text, true)
}

func (c localCommitter) saveDraft(text string, replace bool) error {
	fs, err := repositoryFilesystem(c.repo)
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
	if !replace {
		// Check and create together so concurrent prep commands cannot clobber a draft.
		file, err := fs.OpenFile(commitDraftPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			return errors.New("draft already exists; use --force to replace it")
		}
		if err != nil {
			return err
		}
		_, writeErr := file.Write([]byte(text))
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return errors.Join(err, fs.Remove(commitDraftPath))
		}
		return nil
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
