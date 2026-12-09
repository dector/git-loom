package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"gitloom/pkg/gitloom"
	"gitloom/pkg/vcp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	directory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	model, err := gitloom.New(vcp.Git{
		Backend: vcp.Local{Path: directory},
	})
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(model).Run()
	return err
}
