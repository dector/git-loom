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
	selected     bool
	diffMarker   byte // '+' or '-' for a syntax-highlighted change, including continuations.
}

// Only inputs that affect prepared lines belong here. In particular, scrolling,
// spinner ticks, and unrelated file stats must not rewrap an open diff.
type detailContentKey struct {
	width                                           int
	softWrap, operationsOpen, filesLoading, preview bool
	filesGeneration, operationsGeneration           uint64
	previewSelected                                 int
	hash, message, subject                          string
	diffPath, diffText                              string
	diffLoading                                     bool
	errText                                         string
}

func (m Model) detailContentKey(width int) detailContentKey {
	key := detailContentKey{width: width, operationsOpen: m.operationsOpen}
	if m.operationsOpen {
		key.operationsGeneration = m.operationsGeneration
		return key
	}
	if width <= 0 || len(m.entries) == 0 {
		return key
	}
	key.softWrap = m.softWrap
	key.diffPath = m.diffPath
	if m.diffPath != "" {
		key.diffText, key.diffLoading = m.diffText, m.diffLoading
		if m.diffErr != nil {
			key.errText = m.diffErr.Error()
		}
		return key
	}
	entry := m.entries[m.selected]
	key.hash, key.message, key.subject = entry.fullHash, entry.message, entry.subject
	key.filesGeneration, key.filesLoading = m.filesGeneration, m.filesLoading
	if m.filesErr != nil {
		key.errText = m.filesErr.Error()
	}
	key.preview = m.previewFileList()
	if key.preview {
		key.previewSelected = m.previewSelected
	}
	return key
}

// Keep scrolling bounds and rendering based on the same wrapped content.
func (m Model) detailLines(width int) []detailLine {
	if m.operationsOpen {
		return m.operationsLines(width)
	}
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
	var lines []detailLine
	for index, original := range strings.Split(text, "\n") {
		color, bold := "#87929A", false
		spans, syntax := m.diffSyntax[index-2] // The path and blank line precede the patch.
		var diffMarker byte
		if syntax && (original[0] == '+' || original[0] == '-') {
			diffMarker = original[0]
		}
		if m.diffPath != "" {
			color = "#B0B0B0"
			switch {
			case index == 0, !syntax && (strings.HasPrefix(original, "--- ") || strings.HasPrefix(original, "+++ ")):
				color, bold = "#C4A7E7", true
			case strings.HasPrefix(original, "diff --git "), strings.HasPrefix(original, "@@"):
				color, bold = "#38BDF8", true
			case strings.HasPrefix(original, "index "), strings.HasPrefix(original, "\\ No newline"):
				color = "#87929A"
			case strings.HasPrefix(original, "+"):
				color = "#8FD49B"
			case strings.HasPrefix(original, "-"):
				color = "#F08080"
			case syntax && strings.HasPrefix(original, " "):
				color = "#959595"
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
		selected := m.previewFileList() && m.previewSelected == 0
		offset := 0
		for i, part := range strings.Split(wrapped, "\n") {
			if len(spans) > 0 && part != "" {
				// Wrapping can drop whitespace between parts. Match in order
				// against the original bytes before applying token offsets.
				rest := original[offset:]
				if skip := strings.Index(rest, part); skip >= 0 && strings.TrimSpace(rest[:skip]) == "" {
					offset += skip
					end := offset + len(part)
					part, spans = colorDiffPart(part, color, offset, spans)
					offset = end
				} else {
					spans = nil
				}
			}
			if i == 0 && diffMarker != 0 && len(part) > 0 && part[0] == diffMarker {
				part = ansi.NewStyle().Bold().String() + part[:1] + ansi.NewStyle().Normal().String() + part[1:]
			}
			lines = append(lines, detailLine{text: part, color: color, bold: bold || selected, continuation: i > 0, selected: selected, diffMarker: diffMarker})
		}
	}
	if m.diffPath == "" {
		heading := "Files"
		if !m.filesLoading && m.filesErr == nil && len(m.files) > 0 {
			var total fileStats
			for _, file := range m.files {
				total.pending = total.pending || file.stats.pending
				total.unavailable = total.unavailable || file.stats.unavailable
				if !file.stats.binary {
					total.added += file.stats.added
					total.removed += file.stats.removed
				}
			}
			heading = withFileStats(heading, total, m.fileColumns, width, true)
		}
		lines = append(lines, detailLine{color: "#B0B0B0"}, detailLine{text: ansi.Truncate(heading, width, "…"), color: "#38BDF8", bold: true})
		switch {
		case m.filesLoading && len(m.files) == 0:
			// The initial load has no previous list to display.
		case m.filesErr != nil:
			lines = append(lines, detailLine{text: ansi.Truncate("files: "+cleanText(m.filesErr.Error()), width, "…"), color: "#87929A"})
		case len(m.files) == 0:
			lines = append(lines, detailLine{text: "No changes", color: "#87929A"})
		default:
			columns := m.fileColumns
			for i, file := range m.files {
				selected := m.previewFileList() && m.previewSelected == i+1
				text := field(file.status, fileStatusColor(file.status), selected) + " " + field(cleanText(file.path), "#B0B0B0", selected)
				lines = append(lines, detailLine{text: withFileStats(text, file.stats, columns, width, selected), color: "#B0B0B0", selected: selected})
			}
		}
	}
	return lines
}

func (m *Model) clampDetailsViewport() {
	panelWidth := m.width - 1
	width := max(0, panelWidth-max(2, panelWidth/2)-2)
	if m.focusMode {
		width = max(0, m.width-2)
	}
	visible := max(1, m.height-4)
	key := m.detailContentKey(width)
	if !m.detailPrepared || key != m.detailKey {
		m.detailContent = m.detailLines(width)
		m.detailKey, m.detailPrepared = key, true
		m.detailSelectedFirst, m.detailSelectedLast = -1, -1
		for i, line := range m.detailContent {
			if line.selected {
				if m.detailSelectedFirst < 0 {
					m.detailSelectedFirst = i
				}
				m.detailSelectedLast = i
			}
		}
	}
	lines := m.detailContent
	if m.operationsOpen {
		m.operationsOffset = max(0, min(m.operationsOffset, len(lines)-visible))
		return
	}
	if m.previewFileList() {
		// The commit is one item even when its message spans many screen rows.
		first, last := m.detailSelectedFirst, m.detailSelectedLast
		if first >= 0 {
			if first < m.detailOffset || last-first+1 > visible {
				m.detailOffset = first
			} else if last >= m.detailOffset+visible {
				m.detailOffset = last - visible + 1
			}
		}
	}
	m.detailOffset = max(0, min(m.detailOffset, len(lines)-visible))
}

func helpPanel(width, height int, focus panelFocus, actions helpActions) string {
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	name := "Log"
	switch focus {
	case focusFiles:
		name = "Files"
	case focusDetails:
		name = "Content"
	}
	refresh := "Ctrl+R: refresh repository info"
	if actions.fetch {
		refresh = "Ctrl+R: refresh local info and fetch all remotes"
	}
	lines := []string{"Help — " + name, "", "Global", "Ctrl+Q: quit", refresh}
	if actions.push {
		lines = append(lines, ",gP: git push")
	}
	if actions.pull {
		lines = append(lines, ",gp: git pull")
	}
	lines = append(lines, ",L: logs (latest 100)", ",zf: toggle Focus mode", "Esc: cancel prefix", "?: toggle help", "Shift+W: toggle preview soft-wrap", "", name)
	lines = append(lines, panelHelp(focus, actions)...)
	lines = append(lines, "", "?, Esc: close help")
	var rows []string
	for _, line := range lines[:min(len(lines), innerHeight)] {
		rows = append(rows, lipgloss.NewStyle().
			Background(background).Foreground(lipgloss.Color("#B0B0B0")).
			Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).
			Render(ansi.Truncate(line, innerWidth, "…")))
	}
	return lipgloss.NewStyle().
		Border(panelBorder(true)).
		BorderForeground(panelOutline(true)).BorderBackground(background).
		Background(background).Width(width).Height(height).
		Render(strings.Join(rows, "\n"))
}
