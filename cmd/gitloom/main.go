package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"gitloom/internal/tui"
)

func main() {
	model, err := tui.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(model).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
