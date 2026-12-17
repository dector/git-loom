package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/pkg/gitloom"
	"github.com/dector/git-loom/pkg/vcp"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 {
		return runCommand(args)
	}
	directory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model, err := gitloom.NewWithContext(ctx, vcp.Git{
		Backend: vcp.Local{Path: directory},
	})
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(standalone{Model: model}).Run()
	return err
}

type standalone struct{ tea.Model }

func (m standalone) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(gitloom.CloseRequestedMsg); ok {
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.Model, cmd = m.Model.Update(msg)
	return m, cmd
}

func (m standalone) View() tea.View {
	view := m.Model.View()
	view.AltScreen = true
	return view
}
