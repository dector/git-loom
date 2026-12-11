package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

type workingMsg struct {
	requestID uint64
	filesMsg
}

type workingStatsMsg struct {
	processor *fileDiffProcessor
	stats     []fileStats
}

type workingSnapshot struct {
	filesMsg
	processor *fileDiffProcessor
}

// Read the list first so the preview never has to wait for diffs.
func (m Model) loadWorking() tea.Cmd {
	ctx, reader := m.workingContext, m.fileReader
	requestID := m.refreshRequestID
	return func() tea.Msg {
		result := readFileList(ctx, reader, "")
		if ctx.Err() != nil {
			return nil
		}
		return workingMsg{requestID: requestID, filesMsg: result}
	}
}

func (m *Model) setWorkingFiles(result filesMsg) tea.Cmd {
	snapshot := &workingSnapshot{filesMsg: result}
	m.working = snapshot
	m.updateWorkingTotals()
	if result.err != nil {
		return nil
	}
	processor := newFileDiffProcessor(m.workingContext, m.fileReader, "", result.files)
	snapshot.processor = processor
	if len(result.files) == 0 {
		return nil
	}
	paths := filePaths(result.files)
	return func() tea.Msg {
		stats := processor.processBatch(paths)
		if processor.ctx.Err() != nil {
			return nil
		}
		return workingStatsMsg{processor: processor, stats: stats}
	}
}

func (m *Model) showWorkingFiles() {
	if m.working == nil {
		return // Initial load or repository refresh is still in flight.
	}
	result := m.working.filesMsg
	result.files = slices.Clone(result.files)
	m.setFiles(result)
	m.fileDiffs = m.working.processor
	if result.err == nil {
		m.pruneMarkedPaths()
	}
}

func (m *Model) updateWorkingTotals() {
	working := m.working.filesMsg
	m.workingClean = working.err == nil && len(working.files) == 0
	m.workingStats = fileStats{unavailable: working.err != nil}
	for _, file := range working.files {
		m.workingStats.added += file.stats.added
		m.workingStats.removed += file.stats.removed
		m.workingStats.binary = m.workingStats.binary || file.stats.binary
		m.workingStats.unavailable = m.workingStats.unavailable || file.stats.unavailable
		m.workingStats.pending = m.workingStats.pending || file.stats.pending
	}
}

func (m Model) hasWorkingRow() bool {
	return len(m.entries) > 0 && m.entries[0].fullHash == ""
}

func (m Model) commitCount() int {
	count := len(m.entries)
	if m.hasWorkingRow() {
		count--
	}
	return count
}

func (m Model) selectedWorkingRow() bool {
	return m.hasWorkingRow() && m.selected == 0
}

// Preserve the selected commit across refreshes.
func (m *Model) replaceEntries(commits []logEntry) {
	selectedHash := ""
	if m.selected >= 0 && m.selected < len(m.entries) {
		selectedHash = m.entries[m.selected].fullHash
	}
	m.entries = []logEntry{{subject: "· Uncommitted changes"}}
	m.entries = append(m.entries, commits...)
	if selectedHash == "" {
		m.selected = 0
	}
	for i, entry := range m.entries {
		if entry.fullHash == selectedHash {
			m.selected = i
			break
		}
	}
}
