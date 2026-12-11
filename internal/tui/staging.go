package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const stagedNameColor = "#8BAF92"

type stagingMsg struct {
	started   time.Time
	action    string
	processor *fileDiffProcessor
	staged    map[string]bool
	err       error
}

func (m *Model) toggleStaging() tea.Cmd {
	if m.gitRunning || m.filesLoading || m.filesErr != nil || m.filesRevision != "" || len(m.entries) == 0 || m.entries[m.selected].fullHash != "" || m.fileSelected < 0 || m.fileSelected >= len(m.fileRows) {
		return nil
	}
	row := m.fileRows[m.fileSelected]
	var paths []string
	for _, file := range m.files {
		if file.path == row.path || (row.folder && strings.HasPrefix(file.path, row.path+"/")) {
			paths = append(paths, file.path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	action, run := "stage", m.stageFiles
	if row.staged {
		action, run = "unstage", m.unstageFiles
	}
	if run == nil {
		return nil
	}
	processor, ctx := m.fileDiffs, m.viewContext
	m.gitRunning = true
	m.gitAction = action
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		started := time.Now()
		staged, err := run(ctx, paths)
		return stagingMsg{started: started, action: action, processor: processor, staged: staged, err: err}
	}
}

func (m *Model) applyStagingStatus(msg stagingMsg) {
	if msg.staged == nil || m.working == nil || msg.processor != m.working.processor {
		return
	}
	for i, file := range m.working.files {
		m.working.files[i].staged = msg.staged[file.path]
	}
	if m.fileDiffs != msg.processor {
		return
	}
	for i, file := range m.files {
		m.files[i].staged = msg.staged[file.path]
	}
	m.filesGeneration++
	m.fileRowsDirty = true
}
