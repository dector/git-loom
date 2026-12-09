package gitbackend

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"gitloom/internal/repository"
)

// LocalOpener resolves the directory once so refresh always reopens the same path.
func LocalOpener(path string) (repository.Opener, error) {
	if path == "" {
		return nil, errors.New("local Git repository path is empty")
	}
	directory, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve Git repository path: %w", err)
	}
	return func() (repository.Snapshot, error) { return openLocalRepo(directory) }, nil
}

func openLocalRepo(directory string) (repository.Snapshot, error) {
	r, err := git.PlainOpenWithOptions(directory, &git.PlainOpenOptions{
		DetectDotGit: true, EnableDotGitCommonDir: true,
	})
	if err != nil {
		return repository.Snapshot{}, fmt.Errorf("find Git repository: %w", err)
	}
	if _, err := r.Worktree(); err != nil {
		return repository.Snapshot{}, fmt.Errorf("read Git worktree: %w", err)
	}
	head, err := r.Reference(plumbing.HEAD, false)
	if err != nil {
		return repository.Snapshot{}, fmt.Errorf("read Git HEAD: %w", err)
	}
	revision := head.Hash().String()[:6]
	if head.Type() == plumbing.SymbolicReference {
		revision = head.Target().Short()
	}
	return repository.Snapshot{
		Directory: directory, Revision: revision,
		History:    NewHistory(r),
		Files:      NewFileReader(r),
		Committer:  localCommitter{repo: r},
		PushBranch: branchSync(directory, pushCurrentBranch),
		PullBranch: branchSync(directory, pullCurrentBranch),
		StashFiles: func(ctx context.Context, paths []string, message string) (string, error) {
			worktree, err := r.Worktree()
			if err != nil {
				return "", err
			}
			return stashPaths(ctx, worktree.Filesystem.Root(), paths, message)
		},
		StageFiles: func(paths []string, stage bool) (map[string]bool, error) {
			return stageFiles(r, paths, stage)
		},
		ReadUpstream: func(ctx context.Context) repository.UpstreamResult {
			return checkUpstream(ctx, directory, false)
		},
		FetchUpstream: func(ctx context.Context) repository.UpstreamResult {
			return checkUpstream(ctx, directory, true)
		},
	}, nil
}
