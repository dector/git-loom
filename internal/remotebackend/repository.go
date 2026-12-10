package remotebackend

import (
	"context"
	"time"

	"github.com/dector/git-loom/internal/repository"
	"github.com/dector/git-loom/pkg/strand"
	"github.com/dector/git-loom/pkg/tug"
	"github.com/dector/git-loom/pkg/vcp"
)

// Opener creates a fresh history walk and read handlers without doing I/O.
func Opener(config vcp.Remote) (repository.Opener, error) {
	client, err := tug.NewClient(config.Endpoint, config.Worktree, config.HTTPClient)
	if err != nil {
		return nil, err
	}
	remote := backend{client: client}
	writer := &committer{client: client}
	return func(ctx context.Context) (repository.Snapshot, error) {
		if err := ctx.Err(); err != nil {
			return repository.Snapshot{}, err
		}
		snapshot := repository.Snapshot{
			Directory:    config.Worktree,
			History:      newHistory(client),
			Files:        remote,
			ReadInfo:     remote.readInfo,
			ReadUpstream: remote.upstream(strand.MethodUpstreamStatus),
		}
		if !config.ReadOnly {
			snapshot.DiscoverWrites = func(ctx context.Context) (repository.WriteActions, error) {
				return remote.discoverWrites(ctx, writer, config.AutoFetch)
			}
		}
		return snapshot, nil
	}, nil
}

type backend struct {
	client *tug.Client
}

func (b backend) readInfo(ctx context.Context) (repository.Info, error) {
	var result strand.RepositoryInfoResult
	if err := b.client.Call(ctx, strand.MethodRepositoryInfo, nil, &result); err != nil {
		return repository.Info{}, err
	}
	revision := result.Branch
	if revision == "" {
		revision = result.Head[:min(6, len(result.Head))]
	}
	return repository.Info{Name: result.Name, Revision: revision}, nil
}

func (b backend) ChangedFiles(ctx context.Context, revision string) ([]vcp.FileChange, error) {
	var result strand.ChangesResult
	if err := b.client.Call(ctx, strand.MethodChangesList, strand.ChangesParams{Revision: revision}, &result); err != nil {
		return nil, err
	}
	files := make([]vcp.FileChange, 0, len(result.Files))
	for _, file := range result.Files {
		files = append(files, vcp.FileChange{Path: file.Path, Kind: vcp.ChangeKind(file.Kind), Staged: file.Staged})
	}
	return files, nil
}

func (b backend) DiffFile(ctx context.Context, revision, path string) (vcp.FileDiff, error) {
	var result strand.DiffResult
	err := b.client.Call(ctx, strand.MethodDiffGet, strand.DiffParams{Revision: revision, Path: path}, &result)
	return vcp.FileDiff{Patch: result.Patch, Added: result.Added, Removed: result.Removed, Binary: result.Binary}, err
}

func (b backend) upstream(method strand.Method) repository.UpstreamCheck {
	return func(ctx context.Context) repository.UpstreamResult {
		started := time.Now()
		var result strand.UpstreamResult
		err := b.client.Call(ctx, method, nil, &result)
		status := repository.UpstreamResult{Ahead: result.Ahead, Behind: result.Behind}
		for _, operation := range result.Operations {
			record := repository.Operation{Started: operation.Started, Action: operation.Action, Output: operation.Output}
			if operation.Error != nil {
				record.Err = operation.Error
			}
			status.Operations = append(status.Operations, record)
		}
		if err != nil {
			status.Operations = append(status.Operations, repository.Operation{Started: started, Action: string(method), Err: err})
		}
		return status
	}
}
