package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Keep HEAD label rendering available for future graph navigation.
const showHeadTag = false

var (
	background = lipgloss.Color("#202020")
	outline    = lipgloss.Color("#3E484F")
)

func panelBorder(active bool) lipgloss.Border {
	if active {
		return lipgloss.RoundedBorder()
	}
	border := lipgloss.ThickBorder()
	border.TopLeft, border.TopRight = "╭", "╮"
	border.BottomLeft, border.BottomRight = "╰", "╯"
	return border
}

func renderLayout(m Model) string {
	width, height := m.width, m.height
	if width <= 0 || height <= 0 {
		return ""
	}
	cache := m.renderCache
	if cache == nil {
		cache = &renderCache{}
	}
	if width < 5 || height < 5 {
		return cache.small.get(sizeKey{width, height}, func() string {
			return lipgloss.NewStyle().Background(background).Foreground(lipgloss.Color("#B0B0B0")).Width(width).Height(height).Render("")
		}).text
	}
	return cache.layout(m)
}

func renderTopBar(width int, m Model) string {
	resetForeground := ansi.NewStyle().DefaultForegroundColor().String()
	colored := func(text, color string) string {
		return ansi.NewStyle().ForegroundColor(lipgloss.Color(color)).String() + text + resetForeground
	}
	branch := colored("( "+m.revision+")", "#87929A")
	header := m.repository + " " + branch
	if m.ahead > 0 {
		header += " " + colored(fmt.Sprintf("↑%d", m.ahead), "#98C379")
	}
	if m.behind > 0 {
		header += " " + colored(fmt.Sprintf("↓%d", m.behind), "#E06C75")
	}
	topStatus := "? help"
	switch {
	case m.gitRunning:
		action := "pulling"
		switch m.gitAction {
		case "push":
			action = "pushing"
		case "commit":
			action = "committing"
		case "stash":
			action = "stashing"
		}
		topStatus = colored(spinnerFrames[m.spinnerFrame]+" "+action, "#56B6C2")
	case m.upstreamLoading:
		topStatus = colored(spinnerFrames[m.spinnerFrame]+" fetching", "#56B6C2")
	case m.operationErrorUnread:
		topStatus = colored("Error (,L for logs)", "#E06C75")
	}
	return renderBar(width, header, topStatus)
}

func renderBottomBar(width int, m Model) string {
	resetForeground := ansi.NewStyle().DefaultForegroundColor().String()
	colored := func(text, color string) string {
		return ansi.NewStyle().ForegroundColor(lipgloss.Color(color)).String() + text + resetForeground
	}
	status := ""
	switch {
	case m.loadErr != nil:
		status = "log: " + cleanText(m.loadErr.Error())
	case m.loading:
		status = "loading…"
	case len(m.entries) > 0:
		status = fmt.Sprintf("%d/%d", m.selected+1, len(m.entries))
	}
	help := "? help · c/C commit · ,zf Focus · ,g git · ,L logs · j/k move · J/K ±5 · gg first"
	switch m.focus {
	case focusLog:
		help += " · Tab content · Enter files"
	case focusFiles:
		help = "? help · Ins mark · S stash · c/C commit · Space stage · j/k move · Enter fold · Tab content · Esc log"
	case focusDetails:
		if m.previewFileList() {
			help += " · Enter diff · Esc log"
		} else {
			help += " · ^D/U half-page · ^F/B page · Tab/Esc back"
		}
	}
	if m.helpOpen {
		help = "? / Esc close help · Ctrl+Q quit"
	}
	if m.operationsOpen {
		help = "Logs · j/k scroll · gg first · ^D/U half-page · Esc back"
	}
	switch m.prefix {
	case ",":
		help, status = "g - git · z - Focus · L - logs · Esc cancel", ""
	case ",g":
		help, status = "P - push  p - pull", ""
	case ",z":
		help, status = "f - toggle Focus mode · Esc cancel", ""
	}
	if m.operationError != "" {
		help, status = colored(ansi.Truncate(m.operationError, max(0, width-2), "…"), "#E06C75"), ""
	}
	return renderBar(width, help, status)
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

func (m Model) leftPanelFocus() panelFocus {
	if m.focus == focusDetails {
		return m.contentOrigin
	}
	return m.focus
}

func (m Model) leftPanelHeights() (int, int) {
	height := max(0, m.height-2)
	if m.focusMode {
		return height, height
	}
	return leftPanelHeights(height, m.leftPanelFocus())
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
	return commitPanelAt(width, height, m, time.Now())
}

func commitPanelAt(width, height int, m Model, now time.Time) string {
	border := panelOutline(m.focus == focusLog)
	innerWidth, innerHeight := max(0, width-2), max(0, height-2)
	var rows []string
	line := func(text string) string { return renderLogLine(innerWidth, text, background) }
	var cache *commitRowCache
	if m.renderCache != nil && innerWidth > 0 && innerHeight > 0 {
		cache = &m.renderCache.commitRows
		cache.prepare(snapshotKey(m.entries), innerWidth)
	}
	if innerWidth > 0 && innerHeight > 0 {
		if len(m.entries) == 0 {
			message := "No commits"
			if m.loading {
				message = "Loading commits…"
			} else if m.loadErr != nil {
				message = "Unable to load commits"
			}
			rows = append(rows, line(lipgloss.NewStyle().Foreground(lipgloss.Color("#87929A")).Background(background).Render(message)))
		}
		nextEntry := m.offset
		for i := m.offset; i < len(m.entries) && len(rows) < innerHeight; i++ {
			entry := m.entries[i]
			if innerHeight > 1 && len(rows)+entry.logRows() > innerHeight {
				break
			}
			selected := i == m.selected
			age := ""
			if innerWidth >= 24 && entry.fullHash != "" {
				age = relativeTime(now, entry.when)
			}
			render := func() [2]string {
				return renderCommitRows(entry, innerWidth, selected, age, m.workingClean, m.workingStats)
			}
			var rendered [2]string
			if cache != nil && entry.fullHash != "" {
				rendered = cache.get(commitRowKey{i, selected}, age, render)
			} else {
				// The working row depends on live stats, not immutable history.
				rendered = render()
			}
			rows = append(rows, rendered[0])
			if rendered[1] != "" && len(rows) < innerHeight {
				rows = append(rows, rendered[1])
			}
			nextEntry = i + 1
		}
		if m.done && nextEntry == len(m.entries) && m.loadErr == nil && m.commitCount() > 0 && len(rows) < innerHeight {
			label := ansi.Truncate("--- end ---", innerWidth, "")
			label = strings.Repeat(" ", max(0, (innerWidth-lipgloss.Width(label))/2)) + label
			muted := ansi.NewStyle().ForegroundColor(lipgloss.Color("#606060"))
			rows = append(rows, line(muted.String()+label+ansi.NewStyle().DefaultForegroundColor().String()))
		}
	}
	panel := renderPanelFrame(width, height, rows, m.focus == focusLog)
	// Replace only the existing top border, keeping the panel dimensions.
	edge := panelBorder(m.focus == focusLog)
	titleText := "━╾ Log ╼"
	if m.focus == focusLog {
		titleText = "── Log ─"
	}
	title := ansi.Truncate(titleText, innerWidth, "")
	top := lipgloss.NewStyle().Foreground(border).Background(background).
		Render(edge.TopLeft + title + strings.Repeat(edge.Top, innerWidth-lipgloss.Width(title)) + edge.TopRight)
	_, body, _ := strings.Cut(panel, "\n")
	return top + "\n" + body
}

func renderLogLine(width int, text string, bg color.Color) string {
	return lipgloss.NewStyle().Background(bg).Width(width).MaxWidth(width).Height(1).MaxHeight(1).Render(text)
}

func renderCommitRows(entry logEntry, innerWidth int, selected bool, age string, workingClean bool, workingStats fileStats) (rows [2]string) {
	rowBackground := background
	if selected {
		rowBackground = lipgloss.Color("#303030")
	}
	span := func(text, color string) string {
		style := ansi.NewStyle().ForegroundColor(lipgloss.Color(color))
		if selected {
			style = style.Bold()
		}
		// Reset only field attributes, not the row's background.
		reset := ansi.NewStyle().Normal().DefaultForegroundColor()
		return style.String() + text + reset.String()
	}
	node := "○"
	if entry.isHead {
		node = "●"
	} else if entry.isBranchTip {
		node = "◉"
	}
	nodeColor := "#38BDF8"
	hashColor := "#FFC176"
	subjectColor := "#B0B0B0"
	ageColor := "#87929A"
	if entry.localOnly {
		nodeColor = "#7896AD"
		hashColor = "#B39A78"
		subjectColor = "#909090"
		ageColor = "#707B83"
		if entry.isHead {
			node = "⊙"
		} else if !entry.isBranchTip {
			node = "◌"
		}
	}
	graph := ""
	for _, cell := range entry.graph {
		switch cell {
		case '*':
			graph += span(node, nodeColor)
		case '|':
			graph += span("│", "#38BDF8")
		default:
			graph += span(string(cell), "#38BDF8")
		}
	}
	text := ""
	if entry.fullHash != "" {
		text = graph + " " + span(entry.hash, hashColor)
	}
	refText := ""
	for _, ref := range entry.refs {
		if ref == "HEAD" && !showHeadTag {
			continue
		}
		chip := ansi.NewStyle().ForegroundColor(background).BackgroundColor(lipgloss.Color(nodeColor))
		if selected {
			chip = chip.Bold()
		}
		restore := ansi.NewStyle().Normal().DefaultForegroundColor().BackgroundColor(rowBackground)
		refText += span("▐", nodeColor) + chip.String() + ref + restore.String() + span("▌", nodeColor)
	}
	if entry.fullHash == "" {
		workingColor := "#B39A78"
		if workingClean {
			workingColor = "#87929A"
		}
		text = span(entry.subject, workingColor)
		if workingClean {
			text = withRowSuffix(text, span("none", "#87929A"), innerWidth)
		} else {
			text = withFileStats(text, workingStats,
				statsColumns([]fileChange{{stats: workingStats}}), innerWidth, selected)
		}
	} else {
		text += " " + span(entry.subject, subjectColor)
	}
	// Truncate ANSI-styled content without losing field colors or
	// letting the subject displace the right-aligned timestamp.
	if age != "" {
		textWidth := max(1, innerWidth-lipgloss.Width(age)-1)
		text = ansi.Truncate(text, textWidth, "…")
		text += strings.Repeat(" ", max(1, innerWidth-lipgloss.Width(text)-lipgloss.Width(age))) + span(age, ageColor)
	}
	rows[0] = renderLogLine(innerWidth, ansi.Truncate(text, innerWidth, "…"), rowBackground)
	if entry.logRows() == 2 {
		// Keep the hook beneath this commit's node, including nested lanes.
		indent := 0
		if nodeIndex := strings.Index(entry.graph, "*"); nodeIndex >= 0 {
			indent = lipgloss.Width(entry.graph[:nodeIndex])
		}
		labels := strings.Repeat(" ", indent) + span("╰─", nodeColor) + refText
		rows[1] = renderLogLine(innerWidth, ansi.Truncate(labels, innerWidth, "…"), rowBackground)
	}
	return rows
}

// renderPanelFrame assembles final-width, single-line rows without measuring or
// wrapping them again. Dimensions include the border; missing rows use the
// existing panel background. Row styles are preserved, including blank cells.
func renderPanelFrame(width, height int, rows []string, focused bool) string {
	// Lip Gloss keeps one blank content row even when only the borders fit.
	// Preserve that minimum for tiny panels; the layout consumes these rows.
	innerWidth, innerHeight := max(0, width-2), max(1, height-2)
	edge := panelBorder(focused)
	style := lipgloss.NewStyle().Foreground(panelOutline(focused)).Background(background)
	top := style.Render(edge.TopLeft + strings.Repeat(edge.Top, innerWidth) + edge.TopRight)
	bottom := style.Render(edge.BottomLeft + strings.Repeat(edge.Bottom, innerWidth) + edge.BottomRight)
	left, right := style.Render(edge.Left), style.Render(edge.Right)
	blank := lipgloss.NewStyle().Background(background).Render(strings.Repeat(" ", innerWidth))

	framed := make([]string, 0, innerHeight+2)
	framed = append(framed, top)
	for i := 0; i < innerHeight; i++ {
		row := blank
		if i < len(rows) {
			row = rows[i]
		}
		framed = append(framed, left+row+right)
	}
	return strings.Join(append(framed, bottom), "\n")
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
	lines := m.detailContent
	if innerWidth > 0 && innerHeight > 0 {
		start := min(m.detailOffset, len(lines))
		for _, line := range lines[start:min(len(lines), start+innerHeight)] {
			text := line.text
			if line.bold {
				text = ansi.NewStyle().Bold().String() + text + ansi.NewStyle().Normal().String()
			}
			if m.softWrap && line.continuation && innerWidth > 2 {
				muted := ansi.NewStyle().ForegroundColor(lipgloss.Color("#87929A"))
				restore := ansi.NewStyle().ForegroundColor(lipgloss.Color(line.color))
				text = muted.String() + "↪ " + restore.String() + text
			}
			rowBackground := background
			switch {
			case line.diffMarker == '+':
				rowBackground = lipgloss.Color("#2C4032")
			case line.diffMarker == '-':
				rowBackground = lipgloss.Color("#432D30")
			case line.selected:
				rowBackground = lipgloss.Color("#303030")
			}
			rows = append(rows, lipgloss.NewStyle().
				Background(rowBackground).Foreground(lipgloss.Color(line.color)).
				Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).
				Render(ansi.Truncate(text, innerWidth, "…")))
		}
	}
	panel := renderPanelFrame(width, height, rows, m.focus == focusDetails)
	if innerWidth == 0 || innerHeight == 0 || len(lines) <= innerHeight {
		return panel
	}

	thumbHeight := max(1, innerHeight*innerHeight/len(lines))
	offset := max(0, min(m.detailOffset, len(lines)-innerHeight))
	thumbTop := offset * (innerHeight - thumbHeight) / (len(lines) - innerHeight)
	thumb := lipgloss.NewStyle().
		Foreground(panelOutline(m.focus == focusDetails)).
		Background(background).Render("▓")
	panelRows := strings.Split(panel, "\n")
	for row := 1 + thumbTop; row < 1+thumbTop+thumbHeight; row++ {
		// Replace only the right border cell; leave content and corners intact.
		panelRows[row] = ansi.Cut(panelRows[row], 0, width-1) + thumb
	}
	return strings.Join(panelRows, "\n")
}
