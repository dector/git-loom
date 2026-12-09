package tui

import (
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/internal/repository"
)

func compactPath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == home {
		return "~"
	}
	if relative, err := filepath.Rel(home, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "~" + string(filepath.Separator) + relative
	}
	return path
}

type upstreamMsg struct {
	repository.UpstreamResult
	afterFetch bool
}

func (m Model) checkUpstream() tea.Cmd {
	check, fetch := m.readUpstream, m.fetchUpstream != nil
	if fetch {
		check = m.fetchUpstream
	}
	if check == nil {
		return nil
	}
	return func() tea.Msg {
		ctx := m.viewContext
		if !networkMu.lockContext(ctx) {
			return nil
		}
		defer networkMu.Unlock()
		result := check(ctx)
		if ctx.Err() != nil {
			return nil
		}
		return upstreamMsg{UpstreamResult: result, afterFetch: fetch}
	}
}

func (m *Model) startUpstreamCheck() tea.Cmd {
	if m.upstreamChecking {
		return nil
	}
	cmd := m.checkUpstream()
	m.upstreamChecking = cmd != nil
	m.upstreamLoading = m.upstreamChecking && m.fetchUpstream != nil
	if m.upstreamLoading {
		m.spinnerFrame = 0
	}
	return cmd
}
