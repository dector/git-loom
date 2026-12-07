package tui

import tea "charm.land/bubbletea/v2"

type panelFocus int

const (
	focusLog panelFocus = iota
	focusFiles
	focusDetails
)

type Model struct {
	width, height                    int
	repository, revision             string
	history                          *history
	entries                          []logEntry
	selected, offset                 int
	pendingG                         bool
	focus                            panelFocus
	loading, done                    bool
	loadErr                          error
	files                            []fileChange
	filesRevision                    string
	filesLoading                     bool
	filesErr                         error
	filesRequestID                   uint64
	fileSelected, fileOffset         int
	collapsed                        map[string]bool
	diffPath, diffRevision, diffText string
	diffLoading                      bool
	diffErr                          error
	diffRequestID                    uint64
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
	case diffMsg:
		if msg.requestID == m.diffRequestID {
			m.diffText, m.diffErr, m.diffLoading = msg.text, msg.err, false
		}
	case filesMsg:
		if msg.requestID == m.filesRequestID && msg.revision == m.filesRevision {
			m.files, m.filesErr, m.filesLoading = msg.files, msg.err, false
		}
	case batchMsg:
		m.entries = append(m.entries, msg.entries...)
		m.loading, m.done, m.loadErr = false, msg.done, msg.err
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "g" && (m.focus == focusLog || m.focus == focusFiles) {
			if m.pendingG {
				if m.focus == focusLog {
					m.selected = 0
				} else {
					m.fileSelected = 0
				}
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
			} else if m.focus == focusFiles {
				rows := fileTreeRows(m.files, m.collapsed)
				if m.fileSelected < len(rows) && rows[m.fileSelected].folder {
					if m.collapsed == nil {
						m.collapsed = make(map[string]bool)
					}
					path := rows[m.fileSelected].path
					m.collapsed[path] = !m.collapsed[path]
				}
			}
		case "esc":
			if m.focus == focusFiles {
				m.focus = focusLog
			}
		default:
			if m.focus == focusFiles {
				switch key {
				case "j", "down":
					m.fileSelected++
				case "k", "up":
					m.fileSelected--
				case "J", "shift+j", "shift+J":
					m.fileSelected += 5
				case "K", "shift+k", "shift+K":
					m.fileSelected -= 5
				}
			} else if m.focus == focusLog {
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
			if revision != m.filesRevision {
				m.fileSelected, m.fileOffset, m.collapsed = 0, 0, nil
			}
			m.filesRevision, m.filesLoading, m.filesErr = revision, true, nil
			m.files = nil
			m.filesRequestID++
			commands = append(commands, m.loadFiles())
		}
	}
	m.clampFilesViewport()
	path := m.diffPath
	if m.focus == focusLog {
		path = ""
	}
	if m.focus == focusFiles {
		path = ""
		rows := fileTreeRows(m.files, m.collapsed)
		if m.fileSelected < len(rows) && !rows[m.fileSelected].folder {
			path = rows[m.fileSelected].path
		}
	}
	if path != m.diffPath || m.diffRevision != m.filesRevision || refreshFiles {
		m.diffPath, m.diffRevision = path, m.filesRevision
		m.diffText, m.diffErr, m.diffLoading = "", nil, path != ""
		m.diffRequestID++
		if path != "" {
			commands = append(commands, m.loadDiff())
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

func (m Model) loadDiff() tea.Cmd {
	return func() tea.Msg {
		result := readDiff(m.history.repo, m.diffRevision, m.diffPath)
		result.requestID = m.diffRequestID
		return result
	}
}

func (m *Model) clampFilesViewport() {
	rows := fileTreeRows(m.files, m.collapsed)
	m.fileSelected = max(0, min(m.fileSelected, len(rows)-1))
	_, height := leftPanelHeights(max(0, m.height-2), m.focus)
	visible := max(1, height-2)
	m.fileOffset = max(0, min(m.fileOffset, len(rows)-visible))
	if m.fileSelected < m.fileOffset {
		m.fileOffset = m.fileSelected
	}
	if m.fileSelected >= m.fileOffset+visible {
		m.fileOffset = m.fileSelected - visible + 1
	}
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
