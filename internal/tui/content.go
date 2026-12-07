package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type detailLine struct {
	text         string
	color        string
	bold         bool
	continuation bool
}

// Keep scrolling bounds and rendering based on the same wrapped content.
func (m Model) detailLines(width int) []detailLine {
	if m.operationsOpen {
		return m.operationsLines(width)
	}
	if width <= 0 || len(m.entries) == 0 {
		return nil
	}
	if m.previewFileList() {
		switch {
		case m.filesLoading:
			return []detailLine{{text: "Loading files…", color: "#87929A"}}
		case m.filesErr != nil:
			return []detailLine{{text: ansi.Truncate("files: "+cleanText(m.filesErr.Error()), width, "…"), color: "#87929A"}}
		case len(m.files) == 0:
			return []detailLine{{text: "No changes", color: "#87929A"}}
		}
		columns := statsColumns(m.files)
		lines := make([]detailLine, 0, len(m.files))
		for i, file := range m.files {
			selected := i == m.previewSelected
			marker, color := "  ", "#B0B0B0"
			if selected {
				marker, color = "› ", "#38BDF8"
			}
			text := field(marker, color, selected) + field(file.status, fileStatusColor(file.status), selected) + " " + field(cleanText(file.path), color, selected)
			lines = append(lines, detailLine{text: withFileStats(text, file.stats, columns, width, selected), color: color, bold: selected})
		}
		return lines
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
	var lines []detailLine
	for index, original := range strings.Split(text, "\n") {
		color, bold := "#87929A", false
		if m.diffPath != "" {
			color = "#B0B0B0"
			switch {
			case index == 0, strings.HasPrefix(original, "--- "), strings.HasPrefix(original, "+++ "):
				color, bold = "#C4A7E7", true
			case strings.HasPrefix(original, "diff --git "), strings.HasPrefix(original, "@@"):
				color, bold = "#38BDF8", true
			case strings.HasPrefix(original, "index "), strings.HasPrefix(original, "\\ No newline"):
				color = "#87929A"
			case strings.HasPrefix(original, "+"):
				color = "#8FD49B"
			case strings.HasPrefix(original, "-"):
				color = "#F08080"
			}
		} else if entry.fullHash != "" && index == 0 {
			color = "#FFC176"
		} else if (entry.fullHash != "" && index == 2) || (entry.fullHash == "" && index == 0) {
			color, bold = "#B0B0B0", true
		}
		wrapped := original
		if m.softWrap {
			wrapped = ansi.Hardwrap(ansi.Wrap(original, width, ""), width, true)
			if first, _, continued := strings.Cut(wrapped, "\n"); continued && width > 2 {
				// The original row uses the full width; only continuations
				// reserve two cells for the marker and its trailing space.
				rest := strings.TrimLeft(original[len(first):], " ")
				wrapped = first + "\n" + ansi.Hardwrap(ansi.Wrap(rest, width-2, ""), width-2, true)
			}
		}
		for i, part := range strings.Split(wrapped, "\n") {
			lines = append(lines, detailLine{text: part, color: color, bold: bold, continuation: i > 0})
		}
	}
	if m.diffPath == "" {
		lines = append(lines, detailLine{color: "#B0B0B0"}, detailLine{text: "Files", color: "#38BDF8", bold: true})
		switch {
		case m.filesLoading:
			lines = append(lines, detailLine{text: "Loading files…", color: "#87929A"})
		case m.filesErr != nil:
			lines = append(lines, detailLine{text: ansi.Truncate("files: "+cleanText(m.filesErr.Error()), width, "…"), color: "#87929A"})
		case len(m.files) == 0:
			lines = append(lines, detailLine{text: "No changes", color: "#87929A"})
		default:
			columns := statsColumns(m.files)
			for _, file := range m.files {
				text := field(file.status, fileStatusColor(file.status), false) + " " + field(cleanText(file.path), "#B0B0B0", false)
				lines = append(lines, detailLine{text: withFileStats(text, file.stats, columns, width, false), color: "#B0B0B0"})
			}
		}
	}
	return lines
}

func (m *Model) clampDetailsViewport() {
	panelWidth := m.width - 1
	width := max(0, panelWidth-max(2, panelWidth/2)-2)
	visible := max(1, m.height-4)
	if m.operationsOpen {
		m.operationsOffset = max(0, min(m.operationsOffset, len(m.operationsLines(width))-visible))
		return
	}
	if m.previewFileList() {
		if m.previewSelected < m.detailOffset {
			m.detailOffset = m.previewSelected
		}
		if m.previewSelected >= m.detailOffset+visible {
			m.detailOffset = m.previewSelected - visible + 1
		}
	}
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
	lines := []string{"Help — " + name, "", "Global", "q, Ctrl+C: quit", "r: refresh local info and fetch all remotes", ",gP: git push", ",gp: git pull", ",L: logs (latest 100)", "Esc: cancel prefix", "?: toggle help", "Shift+W: toggle preview soft-wrap", "", name}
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
