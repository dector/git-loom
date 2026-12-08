package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type stashResultMsg struct {
	started time.Time
	output  string
	err     error
}

func (m *Model) toggleFileMark() {
	if m.gitRunning || m.filesLoading || m.filesErr != nil || !m.selectedWorkingRow() || m.filesRevision != "" || m.fileSelected < 0 || m.fileSelected >= len(m.fileRows) {
		return
	}
	row := m.fileRows[m.fileSelected]
	if m.markedPaths == nil {
		m.markedPaths = make(map[string]bool)
	}
	for _, file := range m.files {
		if file.path == row.path || row.folder && strings.HasPrefix(file.path, row.path+"/") {
			if row.marked {
				delete(m.markedPaths, file.path)
			} else {
				m.markedPaths[file.path] = true
			}
		}
	}
	m.fileRowsDirty = true
	if m.fileSelected+1 < len(m.fileRows) {
		m.fileSelected++
	}
}

func (m *Model) pruneMarkedPaths() {
	remaining := make(map[string]bool)
	for _, file := range m.files {
		if m.markedPaths[file.path] {
			remaining[file.path] = true
		}
	}
	m.markedPaths = remaining
}

func (m *Model) openStash() {
	if m.filesLoading || m.filesErr != nil || m.filesRevision != "" {
		return
	}
	var files []fileChange
	for _, file := range m.files {
		if m.markedPaths[file.path] {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return
	}
	m.stashOpen, m.stashFiles = true, files
	m.stashDraft, m.stashCursor, m.stashFilesOffset, m.stashError = nil, 0, 0, ""
	m.prefix, m.pendingG = "", [3]bool{}
}

func (m *Model) closeStash() {
	m.stashOpen = false
	m.stashDraft, m.stashCursor, m.stashFilesOffset, m.stashError = nil, 0, 0, ""
	m.stashFiles = nil
}

func (m *Model) insertStashText(text string) {
	text = strings.ReplaceAll(normalizeCommitText(text), "\n", " ")
	editor := Model{commitDraft: m.stashDraft, commitCursor: m.stashCursor}
	editor.insertCommitText(text)
	m.stashDraft, m.stashCursor = editor.commitDraft, editor.commitCursor
}

func (m *Model) handleStashKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.gitRunning {
		return nil
	}
	switch msg.String() {
	case "esc":
		m.closeStash()
	case "enter", "ctrl+enter":
		paths := make([]string, len(m.stashFiles))
		for i, file := range m.stashFiles {
			paths[i] = file.path
		}
		text, repo := strings.TrimSpace(string(m.stashDraft)), m.history.repo
		m.gitRunning, m.gitAction, m.stashError = true, "stash", ""
		return func() tea.Msg {
			networkMu.Lock()
			defer networkMu.Unlock()
			result := stashResultMsg{started: time.Now()}
			worktree, err := repo.Worktree()
			if err != nil {
				result.err = err
				return result
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			result.output, result.err = stashPaths(ctx, worktree.Filesystem.Root(), paths, text)
			return result
		}
	case "pgdown":
		m.stashFilesOffset = min(max(0, len(m.stashFiles)-1), m.stashFilesOffset+1)
	case "pgup":
		m.stashFilesOffset = max(0, m.stashFilesOffset-1)
	case "left":
		m.stashCursor = max(0, m.stashCursor-1)
	case "right":
		m.stashCursor = min(len(m.stashDraft), m.stashCursor+1)
	case "home", "ctrl+a":
		m.stashCursor = 0
	case "end", "ctrl+e":
		m.stashCursor = len(m.stashDraft)
	case "backspace", "ctrl+h":
		if m.stashCursor > 0 {
			m.stashDraft = append(m.stashDraft[:m.stashCursor-1], m.stashDraft[m.stashCursor:]...)
			m.stashCursor--
		}
	case "delete":
		if m.stashCursor < len(m.stashDraft) {
			m.stashDraft = append(m.stashDraft[:m.stashCursor], m.stashDraft[m.stashCursor+1:]...)
		}
	case "ctrl+c":
		m.stashDraft, m.stashCursor = nil, 0
	default:
		m.insertStashText(msg.Text)
	}
	return nil
}
