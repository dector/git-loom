package tui

import tea "charm.land/bubbletea/v2"

type Model struct{}

func New() Model {
	return Model{}
}

func (Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	}
	return m, nil
}

func (Model) View() tea.View {
	view := tea.NewView("Gitloom\n\nPress q or Ctrl+C to quit.\n")
	view.AltScreen = true
	return view
}
