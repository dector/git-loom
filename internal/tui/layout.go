package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	background = lipgloss.Color("#0F1418")
	outline    = lipgloss.Color("#3E484F")
)

func renderLayout(width, height int, repository, revision string) string {
	if width <= 0 || height <= 0 {
		return ""
	}

	canvas := lipgloss.NewStyle().Background(background).Width(width).Height(height)
	if width < 5 || height < 5 {
		return canvas.Render("")
	}

	bodyHeight := height - 2
	panelWidth := width - 1
	leftWidth := max(2, panelWidth*5/12)
	rightWidth := panelWidth - leftWidth

	top := renderBar(width, repository+" | "+revision, "? help")
	bottom := renderBar(width, "j/k move", "")
	left := emptyPanel(leftWidth, bodyHeight, outline)
	right := emptyPanel(rightWidth, bodyHeight, outline)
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
		Width(width).
		Height(1).
		Render(" " + left + gap + right + " ")
}

// Panel dimensions include the border.
func emptyPanel(width, height int, border color.Color) string {
	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(border).
		BorderBackground(background).
		Background(background).
		Width(width).
		Height(height).
		Render("")
}
