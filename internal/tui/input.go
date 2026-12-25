package tui

// Global shortcuts are resolved before modal and panel-local input.
func (m *Model) handleKey(key string) bool {
	if key == "ctrl+q" {
		return true
	}
	if m.prefix != "" {
		prefix := m.prefix
		m.prefix = ""
		switch {
		case prefix == "," && key == "g":
			m.prefix = ",g"
		case prefix == "," && key == "z":
			m.prefix = ",z"
		case prefix == ",z" && key == "f":
			m.focusMode = !m.focusMode
		case prefix == "," && (key == "L" || key == "shift+l" || key == "shift+L"):
			m.operationsOpen = true
			m.operationsOffset = 0
			m.operationErrorUnread = false
			m.helpOpen = false
		case prefix == ",g" && m.pushBranch != nil && (key == "P" || key == "shift+p" || key == "shift+P"):
			m.gitRequested = "push"
		case prefix == ",g" && m.pullBranch != nil && key == "p":
			m.gitRequested = "pull"
		}
		return false
	}
	if key == "," {
		m.prefix = ","
		m.pendingG = [3]bool{}
		return false
	}
	switch key {
	case "ctrl+r":
		m.pendingG = [3]bool{}
		return false
	case "W", "shift+w", "shift+W":
		m.softWrap = !m.softWrap
		m.pendingG = [3]bool{}
		return false
	case "?":
		m.operationsOpen = false
		m.helpOpen = !m.helpOpen
		m.pendingG = [3]bool{}
		return false
	}
	if m.operationsOpen {
		m.handleOperationsKey(key)
		return false
	}
	if m.helpOpen {
		if key == "esc" {
			m.helpOpen = false
		}
		return false
	}
	switch m.focus {
	case focusLog:
		m.handleLogKey(key)
	case focusFiles:
		m.handleFilesKey(key)
	case focusDetails:
		m.handleDetailsKey(key)
	}
	return false
}

func (m *Model) setFocus(focus panelFocus) {
	m.pendingG = [3]bool{}
	m.focus = focus
}

func (m *Model) openContent() {
	m.contentOrigin = m.focus
	if m.focus == focusLog {
		m.diffPath = ""
		m.detailOffset = 0
	}
	m.setFocus(focusDetails)
}

// Each panel owns its sequence state; unrelated keys cancel an unfinished gg.
func (m *Model) navigation(key string) (delta int, first bool) {
	pending := m.pendingG[m.focus]
	m.pendingG[m.focus] = false
	switch key {
	case "g":
		m.pendingG[m.focus] = !pending
		return 0, pending
	case "j", "down":
		return 1, false
	case "k", "up":
		return -1, false
	case "J", "shift+j", "shift+J":
		return 5, false
	case "K", "shift+k", "shift+K":
		return -5, false
	}
	return 0, false
}

func (m *Model) handleLogKey(key string) {
	delta, first := m.navigation(key)
	m.selected += delta
	if first {
		m.selected = 0
	}
	switch key {
	case "tab":
		m.openContent()
	case "enter":
		m.setFocus(focusFiles)
	}
}

func (m *Model) handleFilesKey(key string) {
	delta, first := m.navigation(key)
	m.fileSelected += delta
	if first {
		m.fileSelected = 0
	}
	switch key {
	case "tab":
		m.openContent()
	case "esc":
		m.setFocus(focusLog)
	case "insert":
		m.toggleFileMark()
	case "n":
		m.selectChangedFile(1)
	case "p":
		m.selectChangedFile(-1)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b", "pgdown", "pgup":
		m.scrollDetails(key)
	case "enter":
		rows := m.fileRows
		if m.fileSelected >= 0 && m.fileSelected < len(rows) && rows[m.fileSelected].folder {
			if m.collapsed == nil {
				m.collapsed = make(map[string]bool)
			}
			path := rows[m.fileSelected].path
			m.collapsed[path] = !m.collapsed[path]
			m.fileRowsDirty = true
		} else if m.fileSelected >= 0 && m.fileSelected < len(rows) {
			m.openContent()
		}
	}
}

// Use visible rows so jumps skip folders without unfolding them.
func (m *Model) selectChangedFile(step int) {
	for i := m.fileSelected + step; i >= 0 && i < len(m.fileRows); i += step {
		if !m.fileRows[i].folder {
			m.fileSelected = i
			return
		}
	}
}

func (m Model) previewFileList() bool {
	return m.focus == focusDetails && m.contentOrigin == focusLog && m.diffPath == ""
}

func (m *Model) handleDetailsKey(key string) {
	if m.previewFileList() {
		delta, first := m.navigation(key)
		m.previewSelected += delta
		if first {
			m.previewSelected = 0
		}
		page := max(1, m.height-4)
		switch key {
		case "ctrl+d":
			m.previewSelected += max(1, page/2)
		case "ctrl+u":
			m.previewSelected -= max(1, page/2)
		case "ctrl+f":
			m.previewSelected += max(1, page-2)
		case "ctrl+b":
			m.previewSelected -= max(1, page-2)
		case "enter":
			if !m.filesLoading && m.filesErr == nil && m.previewSelected > 0 && m.previewSelected <= len(m.files) {
				m.diffPath = m.files[m.previewSelected-1].path
				m.diffRequested = true
				m.detailOffset = 0
			}
		case "tab", "esc":
			m.setFocus(focusLog)
		}
		return
	}
	if key == "esc" && m.contentOrigin == focusLog {
		m.diffPath = ""
		m.diffText, m.diffErr, m.diffLoading = "", nil, false
		m.diffRequestID++
		m.detailOffset = 0
		m.pendingG = [3]bool{}
		return
	}
	delta, first := m.navigation(key)
	m.detailOffset += delta
	if first {
		m.detailOffset = 0
	}
	switch key {
	case "tab", "esc":
		m.setFocus(m.contentOrigin)
	default:
		m.scrollDetails(key)
	}
}

func (m *Model) scrollDetails(key string) {
	page := max(1, m.height-4)
	switch key {
	case "ctrl+d":
		m.detailOffset += max(1, page/2)
	case "ctrl+u":
		m.detailOffset -= max(1, page/2)
	case "ctrl+f", "pgdown":
		m.detailOffset += max(1, page-2)
	case "ctrl+b", "pgup":
		m.detailOffset -= max(1, page-2)
	}
}

type helpActions struct {
	stage, commit, stash, fetch, push, pull bool
}

func panelHelp(focus panelFocus, actions helpActions) []string {
	help := []string{"j/k, Up/Down: move", "J/K: move 5 lines", "gg: first line"}
	if actions.commit {
		help = append(help, "c: commit staged changes (working tree)", "C: confirm auto-staging tracked changes and commit")
	}
	if actions.stash {
		help = append(help, "Shift+S: stash marked files (working tree)")
	}
	switch focus {
	case focusLog:
		return append(help, "Tab: content", "Enter: files")
	case focusFiles:
		help = append(help, "Tab: content")
		if actions.stage {
			help = append(help, "Space: stage / unstage file or directory (working tree)")
		}
		if actions.stash {
			help = append(help, "Insert: mark / unmark and move down (not staging)")
		}
		return append(help, "n/p: next/previous changed file", "Enter: open file / fold directory", "Ctrl+D/U: content half-page down/up", "PgDn/PgUp, Ctrl+F/B: content page down/up", "Esc: log")
	default:
		return append(help, "Enter: open selected preview file", "Ctrl+D/U: half-page down/up", "Ctrl+F/B: page down/up", "Esc: close diff / return to source panel", "Tab: return to source panel")
	}
}
