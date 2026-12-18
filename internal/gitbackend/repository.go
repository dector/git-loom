package gitbackend

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/dector/git-loom/internal/repository"
	"github.com/dector/git-loom/pkg/vcp"
)

// LocalOpener resolves the directory once so refresh always reopens the same path.
func LocalOpener(path string, operations vcp.GitOperations) (repository.Opener, error) {
	if path == "" {
		return nil, errors.New("local Git repository path is empty")
	}
	directory, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve Git repository path: %w", err)
	}
	return func(ctx context.Context) (repository.Snapshot, error) {
		return openLocalRepo(ctx, directory, operations)
	}, nil
}

func openLocalRepo(ctx context.Context, directory string, operations vcp.GitOperations) (repository.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return repository.Snapshot{}, err
	}
	options := &git.PlainOpenOptions{DetectDotGit: true, EnableDotGitCommonDir: true}
	r, err := git.PlainOpenWithOptions(directory, options)
	if err != nil {
		return repository.Snapshot{}, fmt.Errorf("find Git repository: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return repository.Snapshot{}, err
	}
	if _, err := r.Worktree(); err != nil {
		return repository.Snapshot{}, fmt.Errorf("read Git worktree: %w", err)
	}
	head, err := r.Reference(plumbing.HEAD, false)
	if err != nil {
		return repository.Snapshot{}, fmt.Errorf("read Git HEAD: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return repository.Snapshot{}, err
	}
	revision := head.Hash().String()[:6]
	if head.Type() == plumbing.SymbolicReference {
		revision = head.Target().Short()
	}
	// The TUI reads history and working files concurrently. Keep their lazy
	// go-git pack indexes separate, and don't share either with write actions.
	historyRepo, err := git.PlainOpenWithOptions(directory, options)
	if err != nil {
		return repository.Snapshot{}, fmt.Errorf("open Git history: %w", err)
	}
	filesRepo, err := git.PlainOpenWithOptions(directory, options)
	if err != nil {
		return repository.Snapshot{}, fmt.Errorf("open Git files: %w", err)
	}
	snapshot := repository.Snapshot{
		Directory: directory, Revision: revision,
		History: NewHistory(historyRepo),
		Files:   NewFileReader(filesRepo),
		ReadUpstream: func(ctx context.Context) repository.UpstreamResult {
			return checkUpstream(ctx, directory, false)
		},
	}
	if operations.Commit {
		snapshot.Committer = localCommitter{repo: r}
	}
	if operations.Push {
		snapshot.PushBranch = branchSync(directory, pushCurrentBranch)
	}
	if operations.Pull {
		snapshot.PullBranch = branchSync(directory, pullCurrentBranch)
	}
	if operations.Stash {
		snapshot.StashFiles = func(ctx context.Context, paths []string, message string) (string, error) {
			worktree, err := r.Worktree()
			if err != nil {
				return "", err
			}
			return stashPaths(ctx, worktree.Filesystem.Root(), paths, message)
		}
	}
	if operations.Stage {
		changeStage := func(stage bool) repository.Stager {
			return func(_ context.Context, paths []string) (map[string]bool, error) {
				return stageFiles(r, paths, stage)
			}
		}
		snapshot.StageFiles, snapshot.UnstageFiles = changeStage(true), changeStage(false)
	}
	if operations.AutoFetch {
		snapshot.FetchUpstream = func(ctx context.Context) repository.UpstreamResult {
			return checkUpstream(ctx, directory, true)
		}
	}
	return snapshot, nil
}
