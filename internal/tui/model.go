package tui

import tea "charm.land/bubbletea/v2"

type Model struct {
	width      int
	height     int
	repository string
	revision   string
}

func New() (Model, error) {
	repository, revision, err := readRepository()
	if err != nil {
		return Model{}, err
	}
	return Model{repository: repository, revision: revision}, nil
}

func (Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m Model) View() tea.View {
	view := tea.NewView(renderLayout(m.width, m.height, m.repository, m.revision))
	view.AltScreen = true
	return view
}
