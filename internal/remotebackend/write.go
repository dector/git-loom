package remotebackend

import (
	"context"
	"errors"
	"sync"

	"github.com/dector/git-loom/internal/repository"
	"github.com/dector/git-loom/pkg/strand"
	"github.com/dector/git-loom/pkg/tug"
)

func (b backend) discoverWrites(ctx context.Context, writer *committer, autoFetch bool) (repository.WriteActions, error) {
	var result strand.CapabilitiesResult
	if err := b.client.Call(ctx, strand.MethodCapabilities, nil, &result); err != nil {
		return repository.WriteActions{}, err
	}
	var actions repository.WriteActions
	for _, method := range result.Writes {
		switch method {
		case strand.MethodStage:
			actions.StageFiles = b.stage(method)
		case strand.MethodUnstage:
			actions.UnstageFiles = b.stage(method)
		case strand.MethodCommit:
			actions.Committer = writer
		case strand.MethodStash:
			actions.StashFiles = b.stash
		case strand.MethodPull:
			actions.PullBranch = b.syncBranch(method)
		case strand.MethodPush:
			actions.PushBranch = b.syncBranch(method)
		case strand.MethodFetch:
			if autoFetch {
				actions.FetchUpstream = b.upstream(method)
			}
		}
	}
	return actions, nil
}

func (b backend) stage(method strand.Method) repository.Stager {
	return func(ctx context.Context, paths []string) (map[string]bool, error) {
		var result strand.StageResult
		err := b.client.Call(ctx, method, strand.StageParams{Paths: paths}, &result)
		return result.Staged, err
	}
}

func (b backend) stash(ctx context.Context, paths []string, message string) (string, error) {
	var result strand.OperationResult
	err := b.client.Call(ctx, strand.MethodStash, strand.StashParams{Paths: paths, Message: message}, &result)
	return result.Output, err
}

func (b backend) syncBranch(method strand.Method) repository.BranchSync {
	return func(ctx context.Context) (string, error) {
		var result strand.OperationResult
		err := b.client.Call(ctx, method, nil, &result)
		return result.Output, err
	}
}

type committer struct {
	client *tug.Client

	// The draft belongs to this view, not to the server's worktree.
	mu    sync.Mutex
	draft string
}

func (c *committer) Preview(ctx context.Context) repository.CommitPreview {
	var result strand.CommitPreviewResult
	err := c.client.Call(ctx, strand.MethodCommitPreview, nil, &result)
	files := make([]repository.CommitFile, 0, len(result.Files))
	for _, file := range result.Files {
		files = append(files, repository.CommitFile{
			Path: file.Path, Staged: file.Staged, Unstaged: file.Unstaged, AutoStage: file.AutoStage,
		})
	}
	preview := repository.CommitPreview{Files: files, FilesErr: err}
	if result.HookCount != nil {
		preview.Hooks = *result.HookCount
	} else {
		preview.HooksErr = errors.New("remote hook count unavailable")
	}
	return preview
}

func (c *committer) Commit(ctx context.Context, message string, all bool) (string, string, error) {
	var result strand.CommitResult
	err := c.client.Call(ctx, strand.MethodCommit, strand.CommitParams{Message: message, AllTracked: all}, &result)
	return result.ID, result.Output, err
}

func (c *committer) ReadDraft() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.draft, nil
}

func (c *committer) SaveDraft(draft string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.draft = draft
	return nil
}
