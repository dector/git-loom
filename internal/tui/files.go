package tui

import (
	"context"
	"sort"
	"strings"

	git "github.com/go-git/go-git/v5"
	fdiff "github.com/go-git/go-git/v5/plumbing/format/diff"

	"gitloom/pkg/vcp"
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

func readFiles(ctx context.Context, reader vcp.FileReader, diffRepo *git.Repository, revision string) filesMsg {
	if err := ctx.Err(); err != nil {
		return filesMsg{revision: revision, err: err}
	}
	result := readFileList(ctx, reader, revision)
	if result.err == nil {
		result.processor = newFileDiffProcessor(ctx, diffRepo, revision, result.files)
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
