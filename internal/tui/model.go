package tui

import tea "charm.land/bubbletea/v2"

type panelFocus int

const (
	focusLog panelFocus = iota
	focusFiles
	focusDetails
)

type Model struct {
	width, height        int
	repository, revision string
	history              *history
	entries              []logEntry
	selected, offset     int
	pendingG             bool
	focus                panelFocus
	loading, done        bool
	loadErr              error
	files                []fileChange
	filesRevision        string
	filesLoading         bool
	filesErr             error
	filesRequestID       uint64
}

func New() (Model, error) {
	repo, err := readRepository()
	if err != nil {
		return Model{}, err
	}
	return Model{
		repository: cleanText(repo.name), revision: cleanText(repo.revision),
		history: repo.history, loading: true,
		entries:      []logEntry{{subject: "~~ uncomited ~~"}},
		filesLoading: true, filesRequestID: 1,
	}, nil
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadBatch(), m.loadFiles())
}

func (m Model) loadFiles() tea.Cmd {
	revision := m.entries[m.selected].fullHash
	return func() tea.Msg {
		result := readFiles(m.history.repo, revision)
		result.requestID = m.filesRequestID
		return result
	}
}

func (m Model) loadBatch() tea.Cmd {
	return func() tea.Msg { return m.history.batch() }
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	refreshFiles := false
	var commands []tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case filesMsg:
		if msg.requestID == m.filesRequestID && msg.revision == m.filesRevision {
			m.files, m.filesErr, m.filesLoading = msg.files, msg.err, false
		}
	case batchMsg:
		m.entries = append(m.entries, msg.entries...)
		m.loading, m.done, m.loadErr = false, msg.done, msg.err
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "g" && m.focus == focusLog {
			if m.pendingG {
				m.selected = 0
			}
			m.pendingG = !m.pendingG
		} else {
			m.pendingG = false
		}
		switch key {
		case "q", "ctrl+c":
			return m, tea.Sequence(func() tea.Msg { m.history.close(); return nil }, tea.Quit)
		case "tab":
			m.focus = (m.focus + 1) % 3
			refreshFiles = m.focus == focusFiles && m.selected == 0
		case "shift+tab":
			m.focus = (m.focus + 2) % 3
			refreshFiles = m.focus == focusFiles && m.selected == 0
		case "enter":
			if m.focus == focusLog {
				m.focus = focusFiles
				refreshFiles = m.selected == 0
			}
		case "esc":
			if m.focus == focusFiles {
				m.focus = focusLog
			}
		default:
			if m.focus == focusLog {
				switch key {
				case "j", "down":
					m.selected++
				case "k", "up":
					m.selected--
				case "J", "shift+j", "shift+J":
					m.selected += 5
				case "K", "shift+k", "shift+K":
					m.selected -= 5
				}
			}
		}
	}
	m.clampViewport()
	if len(m.entries) > 0 {
		revision := m.entries[m.selected].fullHash
		if revision != m.filesRevision || refreshFiles {
			m.filesRevision, m.filesLoading, m.filesErr = revision, true, nil
			m.files = nil
			m.filesRequestID++
			commands = append(commands, m.loadFiles())
		}
	}
	// Only one command may be in flight. Filling a tall viewport also loads
	// another batch without requiring an extra key press.
	if !m.loading && !m.done && m.selected+m.visibleEntries()+20 >= len(m.entries) {
		m.loading = true
		commands = append(commands, m.loadBatch())
	}
	return m, tea.Batch(commands...)
}

func (m Model) visibleEntries() int {
	logHeight, _ := leftPanelHeights(max(0, m.height-2), m.focus)
	return max(1, logHeight-2)
}

func (m *Model) clampViewport() {
	m.selected = max(0, min(m.selected, len(m.entries)-1))
	visible := m.visibleEntries()
	rows := len(m.entries)
	showEnd := m.done && m.loadErr == nil && rows > 1
	if showEnd {
		rows++
	}
	m.offset = max(0, min(m.offset, rows-visible))
	if m.selected < m.offset {
		m.offset = m.selected
	}
	if m.selected >= m.offset+visible {
		m.offset = m.selected - visible + 1
	}
	// Keep the end label visible beside the final selection, when both fit.
	if showEnd && m.selected == len(m.entries)-1 && visible > 1 {
		m.offset = max(m.offset, rows-visible)
	}
}

func (m Model) View() tea.View {
	view := tea.NewView(renderLayout(m))
	view.AltScreen = true
	return view
}
