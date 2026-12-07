package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	background = lipgloss.Color("#202020")
	outline    = lipgloss.Color("#3E484F")
)

func renderLayout(m Model) string {
	width, height := m.width, m.height
	if width <= 0 || height <= 0 {
		return ""
	}

	canvas := lipgloss.NewStyle().Background(background).Foreground(lipgloss.Color("#B0B0B0")).Width(width).Height(height)
	if width < 5 || height < 5 {
		return canvas.Render("")
	}

	bodyHeight := height - 2
	panelWidth := width - 1
	leftWidth := max(2, panelWidth/2)
	rightWidth := panelWidth - leftWidth

	top := renderBar(width, m.repository+" | "+m.revision, "? help")
	status := ""
	switch {
	case m.loadErr != nil:
		status = "log: " + cleanText(m.loadErr.Error())
	case m.loading:
		status = "loading…"
	case len(m.entries) > 0:
		status = fmt.Sprintf("%d/%d", m.selected+1, len(m.entries))
	}
	help := "Tab focus"
	if m.focus == focusLog {
		help += " · j/k move · J/K ±5 · gg first · Enter files"
	} else if m.focus == focusFiles {
		help += " · j/k move · J/K ±5 · gg first · Enter fold · Esc log"
	}
	bottom := renderBar(width, help, status)
	logHeight, filesHeight := leftPanelHeights(bodyHeight, m.focus)
	left := lipgloss.JoinVertical(lipgloss.Left,
		commitPanel(leftWidth, logHeight, m), filesPanel(leftWidth, filesHeight, m))
	right := detailPanel(rightWidth, bodyHeight, m)
	gap := lipgloss.NewStyle().Background(background).Width(1).Height(bodyHeight).Render("")
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, gap, right)
	content := lipgloss.JoinVertical(lipgloss.Left, top, body, bottom)

	return canvas.Render(content)
}

func renderBar(width int, left, right string) string {
	contentWidth := max(0, width-2)
	clip := lipgloss.NewStyle()
	right = clip.MaxWidth(contentWidth).Render(right)
	leftWidth := max(0, contentWidth-lipgloss.Width(right)-1)
	if right == "" {
		leftWidth = contentWidth
	}
	if leftWidth == 0 {
		left = ""
	} else {
		left = clip.MaxWidth(leftWidth).Render(left)
	}
	gap := strings.Repeat(" ", max(0, contentWidth-lipgloss.Width(left)-lipgloss.Width(right)))
	return lipgloss.NewStyle().
		Background(background).
		Foreground(lipgloss.Color("#B0B0B0")).
		Width(width).
		Height(1).
		Render(" " + left + gap + right + " ")
}

func leftPanelHeights(height int, focus panelFocus) (int, int) {
	if height < 4 {
		return height, 0
	}
	filesPercent := 40
	if focus == focusFiles {
		filesPercent = 60
	}
	files := max(3, height*filesPercent/100)
	files = min(files, height-2)
	return height - files, files
}

func panelOutline(focused bool) color.Color {
	if focused {
		return lipgloss.Color("#38BDF8")
	}
	return outline
}

func commitPanel(width, height int, m Model) string {
	border := panelOutline(m.focus == focusLog)
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	var rows []string
	line := func(text string, selected bool) string {
		style := lipgloss.NewStyle().Background(background)
		if selected {
			style = style.Background(lipgloss.Color("#303030"))
		}
		return style.Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).Render(text)
	}
	if innerWidth > 0 && innerHeight > 0 {
		if len(m.entries) == 0 {
			message := "No commits"
			if m.loading {
				message = "Loading commits…"
			} else if m.loadErr != nil {
				message = "Unable to load commits"
			}
			rows = append(rows, line(lipgloss.NewStyle().Foreground(lipgloss.Color("#87929A")).Background(background).Render(message), false))
		}
		now := time.Now()
		for i := m.offset; i < len(m.entries) && len(rows) < innerHeight; i++ {
			entry := m.entries[i]
			span := func(text, color string) string {
				style := ansi.NewStyle().ForegroundColor(lipgloss.Color(color))
				if i == m.selected {
					style = style.Bold()
				}
				// Reset only field attributes, not the row's background.
				reset := ansi.NewStyle().Normal().DefaultForegroundColor()
				return style.String() + text + reset.String()
			}
			node := "○"
			if entry.isHead {
				node = "●"
			}
			graph := strings.NewReplacer("*", node, "|", "│").Replace(entry.graph)
			text := ""
			if entry.fullHash != "" {
				text = span(graph, "#38BDF8") + " " + span(entry.hash, "#FFC176")
			}
			if entry.refs != "" {
				text += " " + span("("+entry.refs+")", "#8ED5FF")
			}
			text += " " + span(entry.subject, "#B0B0B0")
			// Truncate ANSI-styled content without losing field colors or
			// letting the subject displace the right-aligned timestamp.
			age := relativeTime(now, entry.when)
			if innerWidth >= 24 && entry.fullHash != "" {
				textWidth := max(1, innerWidth-lipgloss.Width(age)-1)
				text = ansi.Truncate(text, textWidth, "…")
				text += strings.Repeat(" ", max(1, innerWidth-lipgloss.Width(text)-lipgloss.Width(age))) + span(age, "#87929A")
			}
			rows = append(rows, line(ansi.Truncate(text, innerWidth, "…"), i == m.selected))
		}
		if m.done && m.loadErr == nil && len(m.entries) > 1 && len(rows) < innerHeight {
			label := ansi.Truncate("--- end ---", innerWidth, "")
			label = strings.Repeat(" ", max(0, (innerWidth-lipgloss.Width(label))/2)) + label
			muted := ansi.NewStyle().ForegroundColor(lipgloss.Color("#606060"))
			rows = append(rows, line(muted.String()+label+ansi.NewStyle().DefaultForegroundColor().String(), false))
		}
	}
	panel := lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(border).
		BorderBackground(background).
		Background(background).
		Width(width).Height(height).
		Render(strings.Join(rows, "\n"))
	// Replace only the existing top border, keeping the panel dimensions.
	title := ansi.Truncate("──| Log |", innerWidth, "")
	top := lipgloss.NewStyle().Foreground(border).Background(background).
		Render("┌" + title + strings.Repeat("─", innerWidth-lipgloss.Width(title)) + "┐")
	_, body, _ := strings.Cut(panel, "\n")
	return top + "\n" + body
}

func relativeTime(now, then time.Time) string {
	d := now.Sub(then)
	if d < 0 {
		return "in future"
	}
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/(24*30)))
	default:
		return fmt.Sprintf("%dy ago", int(d.Hours()/(24*365)))
	}
}

// Panel dimensions include the border.
func detailPanel(width, height int, m Model) string {
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	var rows []string
	if innerWidth > 0 && innerHeight > 0 && len(m.entries) > 0 {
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
		} else {
			text = ansi.Wrap(text, innerWidth, "")
		}
		lines := strings.Split(text, "\n")
		for _, line := range lines[:min(len(lines), innerHeight)] {
			color := "#B0B0B0"
			if m.diffPath != "" {
				switch {
				case strings.HasPrefix(line, "+"):
					color = "#8FD49B"
				case strings.HasPrefix(line, "-"):
					color = "#F08080"
				case strings.HasPrefix(line, "@@"):
					color = "#38BDF8"
				}
			}
			rows = append(rows, lipgloss.NewStyle().
				Background(background).Foreground(lipgloss.Color(color)).
				Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).
				Render(ansi.Truncate(line, innerWidth, "…")))
		}
	}
	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(panelOutline(m.focus == focusDetails)).
		BorderBackground(background).
		Background(background).
		Width(width).
		Height(height).
		Render(strings.Join(rows, "\n"))
}
