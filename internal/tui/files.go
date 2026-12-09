package tui

import (
	"context"
	"sort"

	"github.com/dector/git-loom/pkg/vcp"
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

func readFiles(ctx context.Context, reader vcp.FileReader, revision string) filesMsg {
	if err := ctx.Err(); err != nil {
		return filesMsg{revision: revision, err: err}
	}
	result := readFileList(ctx, reader, revision)
	if result.err == nil {
		result.processor = newFileDiffProcessor(ctx, reader, revision, result.files)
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

func readFileList(ctx context.Context, repo vcp.FileReader, revision string) filesMsg {
	result := filesMsg{revision: revision}
	if err := ctx.Err(); err != nil {
		result.err = err
		return result
	}
	changes, err := repo.ChangedFiles(ctx, revision)
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if err != nil {
		result.err = err
		return result
	}
	result.files = make([]fileChange, len(changes))
	for i, change := range changes {
		result.files[i] = fileChange{
			path: change.Path, status: string(change.Kind), staged: change.Staged,
			stats: fileStats{pending: true},
		}
	}
	sort.Slice(result.files, func(i, j int) bool { return result.files[i].path < result.files[j].path })
	return result
}
