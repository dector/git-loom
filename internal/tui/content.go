package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Keep scrolling bounds and rendering based on the same wrapped content.
func (m Model) detailLines(width int) []string {
	if width <= 0 || len(m.entries) == 0 {
		return nil
	}
	entry := m.entries[m.selected]
	text := entry.fullHash + "\n\n" + entry.message
	if entry.fullHash == "" {
		text = entry.subject
	}
	if m.diffPath != "" {
		text = m.diffText
		if m.diffLoading {
			text = "Loading diff…"
		}
		if m.diffErr != nil {
			text = "diff: " + cleanText(m.diffErr.Error())
		}
		text = cleanText(m.diffPath) + "\n\n" + text
	}
	if m.softWrap {
		text = ansi.Wrap(text, width, "")
	}
	return strings.Split(text, "\n")
}

func (m *Model) clampDetailsViewport() {
	panelWidth := m.width - 1
	width := max(0, panelWidth-max(2, panelWidth/2)-2)
	visible := max(1, m.height-4)
	m.detailOffset = max(0, min(m.detailOffset, len(m.detailLines(width))-visible))
}

func helpPanel(width, height int, focus panelFocus) string {
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	name := "Log"
	switch focus {
	case focusFiles:
		name = "Files"
	case focusDetails:
		name = "Content"
	}
	lines := []string{"Help — " + name, "", "Global", "q, Ctrl+C: quit", "?: toggle help", "Shift+W: toggle preview soft-wrap", "", name}
	lines = append(lines, panelHelp(focus)...)
	lines = append(lines, "", "?, Esc: close help")
	var rows []string
	for _, line := range lines[:min(len(lines), innerHeight)] {
		rows = append(rows, lipgloss.NewStyle().
			Background(background).Foreground(lipgloss.Color("#B0B0B0")).
			Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).
			Render(ansi.Truncate(line, innerWidth, "…")))
	}
	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(panelOutline(true)).BorderBackground(background).
		Background(background).Width(width).Height(height).
		Render(strings.Join(rows, "\n"))
}
