package tui

import tea "charm.land/bubbletea/v2"

type workingMsg struct {
	requestID uint64
	filesMsg
}

// Working totals have their own snapshot, independent of the selected commit.
func (m Model) loadWorking() tea.Cmd {
	ctx, reader, diffRepo := m.workingContext, m.fileReader, m.history.repo
	requestID := m.refreshRequestID
	return func() tea.Msg {
		result := readFiles(ctx, reader, diffRepo, "")
		if ctx.Err() != nil {
			return nil
		}
		return workingMsg{requestID: requestID, filesMsg: result}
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
func (m *Model) replaceEntries(commits []logEntry, working filesMsg) {
	selectedHash := ""
	if m.selected >= 0 && m.selected < len(m.entries) {
		selectedHash = m.entries[m.selected].fullHash
	}
	m.workingClean = working.err == nil && len(working.files) == 0
	m.workingStats = fileStats{unavailable: working.err != nil}
	for _, file := range working.files {
		m.workingStats.added += file.stats.added
		m.workingStats.removed += file.stats.removed
		m.workingStats.binary = m.workingStats.binary || file.stats.binary
		m.workingStats.unavailable = m.workingStats.unavailable || file.stats.unavailable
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
