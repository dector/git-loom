package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

var spinnerFrames = [...]string{"◐", "◓", "◑", "◒"}

type spinnerTickMsg struct {
	generation uint64
}

func spinnerTick(generation uint64) tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg {
		return spinnerTickMsg{generation: generation}
	})
}
