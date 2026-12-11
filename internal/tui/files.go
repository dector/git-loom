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
	err       error
}

type fileStatsMsg struct {
	requestID uint64
	revision  string
	stats     []fileStats
}

func filePaths(files []fileChange) []string {
	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.path
	}
	return paths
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

func (m *Model) setFiles(msg filesMsg) {
	m.files, m.filesErr, m.filesLoading = msg.files, msg.err, false
	m.filesGeneration++
	m.fileRowsDirty = true
	m.diffRequested = true
}

func (m *Model) setFileStats(stats []fileStats) {
	for i, stats := range stats {
		m.files[i].stats = stats
	}
	m.filesGeneration++
	m.fileRowsDirty = true
}
