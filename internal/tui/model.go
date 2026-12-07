package tui

import tea "charm.land/bubbletea/v2"

type Model struct {
	width, height        int
	repository, revision string
	history              *history
	entries              []logEntry
	selected, offset     int
	loading, done        bool
	loadErr              error
}

func New() (Model, error) {
	repo, err := readRepository()
	if err != nil {
		return Model{}, err
	}
	return Model{
		repository: cleanText(repo.name), revision: cleanText(repo.revision),
		history: repo.history, loading: true,
	}, nil
}

func (m Model) Init() tea.Cmd {
	return m.loadBatch()
}

func (m Model) loadBatch() tea.Cmd {
	return func() tea.Msg { return m.history.batch() }
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case batchMsg:
		m.entries = append(m.entries, msg.entries...)
		m.loading, m.done, m.loadErr = false, msg.done, msg.err
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Sequence(func() tea.Msg { m.history.close(); return nil }, tea.Quit)
		case "j", "down":
			m.selected++
		case "k", "up":
			m.selected--
		}
	}
	m.clampViewport()
	// Only one command may be in flight. Filling a tall viewport also loads
	// another batch without requiring an extra key press.
	if !m.loading && !m.done && m.selected+m.visibleEntries()+20 >= len(m.entries) {
		m.loading = true
		return m, m.loadBatch()
	}
	return m, nil
}

func (m Model) visibleEntries() int {
	return max(1, (m.height-4)/2)
}

func (m *Model) clampViewport() {
	m.selected = max(0, min(m.selected, len(m.entries)-1))
	visible := m.visibleEntries()
	m.offset = max(0, min(m.offset, len(m.entries)-visible))
	if m.selected < m.offset {
		m.offset = m.selected
	}
	if m.selected >= m.offset+visible {
		m.offset = m.selected - visible + 1
	}
}

func (m Model) View() tea.View {
	view := tea.NewView(renderLayout(m))
	view.AltScreen = true
	return view
}
