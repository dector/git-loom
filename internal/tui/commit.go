package tui

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type commitResultMsg struct {
	started       time.Time
	hash, output  string
	err, draftErr error
}

func (m *Model) openCommit(all bool) tea.Cmd {
	if m.committer == nil {
		return nil
	}
	m.commitOpen, m.commitConfirm, m.commitAll = true, all, all
	m.commitError = ""
	m.prefix, m.pendingG = "", [3]bool{}
	if !m.commitDraftLoaded {
		text, err := m.committer.ReadDraft()
		if err != nil {
			m.commitError = "Read draft: " + err.Error()
		} else {
			m.commitDraft = []rune(normalizeCommitText(text))
			m.commitCursor = len(m.commitDraft)
			m.commitDraftLoaded = true
		}
	}
	m.commitFilesOffset = 0
	return m.loadCommitFiles()
}

func normalizeCommitText(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func (m *Model) insertCommitText(text string) {
	text = normalizeCommitText(text)
	insert := []rune(text)
	draft := make([]rune, 0, len(m.commitDraft)+len(insert))
	draft = append(draft, m.commitDraft[:m.commitCursor]...)
	draft = append(draft, insert...)
	draft = append(draft, m.commitDraft[m.commitCursor:]...)
	m.commitDraft = draft
	m.commitCursor += len(insert)
	m.commitError = ""
}

func (m *Model) handleCommitKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if m.gitRunning {
		return nil
	}
	if key == "esc" {
		if err := m.committer.SaveDraft(string(m.commitDraft)); err != nil {
			m.commitError = "Save draft: " + err.Error()
			return nil
		}
		m.commitOpen = false
		return nil
	}
	if m.commitConfirm {
		switch key {
		case "y", "Y", "enter":
			m.commitConfirm = false
		case "n", "N":
			m.commitOpen = false
		}
		return nil
	}
	switch key {
	case "ctrl+c":
		if len(m.commitDraft) > 0 {
			m.commitClearedDraft = append([]rune(nil), m.commitDraft...)
			m.commitClearedCursor = m.commitCursor
			m.commitDraft, m.commitCursor = nil, 0
			m.commitError = ""
		}
	case "ctrl+shift+c", "ctrl+shift+C":
		if m.commitClearedDraft != nil {
			m.commitDraft, m.commitCursor = m.commitClearedDraft, m.commitClearedCursor
			m.commitClearedDraft, m.commitClearedCursor = nil, 0
			m.commitError = ""
		}
	case "ctrl+enter":
		if m.commitFilesLoading || m.commitFilesError != "" {
			m.commitError = "File status is not ready. Close and reopen the dialog to retry."
			return nil
		}
		text := strings.TrimSpace(string(m.commitDraft))
		if text == "" || strings.TrimSpace(strings.SplitN(string(m.commitDraft), "\n", 2)[0]) == "" {
			m.commitError = "Write a commit subject on the first line."
			return nil
		}
		if err := m.committer.SaveDraft(string(m.commitDraft)); err != nil {
			m.commitError = "Save draft: " + err.Error()
			return nil
		}
		m.gitRunning, m.gitAction, m.commitError = true, "commit", ""
		return m.runCommit(text)
	case "enter", "shift+enter", "ctrl+j":
		m.insertCommitText("\n")
	case "pgdown":
		m.commitFilesOffset = min(max(0, len(m.commitFiles)-1), m.commitFilesOffset+1)
	case "pgup":
		m.commitFilesOffset = max(0, m.commitFilesOffset-1)
	case "left":
		m.commitCursor = max(0, m.commitCursor-1)
	case "right":
		m.commitCursor = min(len(m.commitDraft), m.commitCursor+1)
	case "home", "ctrl+a":
		for m.commitCursor > 0 && m.commitDraft[m.commitCursor-1] != '\n' {
			m.commitCursor--
		}
	case "end", "ctrl+e":
		for m.commitCursor < len(m.commitDraft) && m.commitDraft[m.commitCursor] != '\n' {
			m.commitCursor++
		}
	case "up", "down":
		start := m.commitCursor
		for start > 0 && m.commitDraft[start-1] != '\n' {
			start--
		}
		column := m.commitCursor - start
		if key == "up" && start > 0 {
			end := start - 1
			start = end
			for start > 0 && m.commitDraft[start-1] != '\n' {
				start--
			}
			m.commitCursor = min(start+column, end)
		} else if key == "down" {
			end := m.commitCursor
			for end < len(m.commitDraft) && m.commitDraft[end] != '\n' {
				end++
			}
			if end < len(m.commitDraft) {
				start = end + 1
				end = start
				for end < len(m.commitDraft) && m.commitDraft[end] != '\n' {
					end++
				}
				m.commitCursor = min(start+column, end)
			}
		}
	case "backspace", "ctrl+h":
		if m.commitCursor > 0 {
			m.commitDraft = append(m.commitDraft[:m.commitCursor-1], m.commitDraft[m.commitCursor:]...)
			m.commitCursor--
		}
	case "delete":
		if m.commitCursor < len(m.commitDraft) {
			m.commitDraft = append(m.commitDraft[:m.commitCursor], m.commitDraft[m.commitCursor+1:]...)
		}
	default:
		m.insertCommitText(msg.Text)
	}
	return nil
}

func (m Model) runCommit(text string) tea.Cmd {
	committer, all, ctx := m.committer, m.commitAll, m.viewContext
	return func() tea.Msg {
		if !networkMu.lockContext(ctx) {
			return nil
		}
		defer networkMu.Unlock()
		result := commitResultMsg{started: time.Now()}
		result.hash, result.output, result.err = committer.Commit(ctx, text, all)
		if result.err == nil {
			result.draftErr = committer.SaveDraft("")
		}
		return result
	}
}
