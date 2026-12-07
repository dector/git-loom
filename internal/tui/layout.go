package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

var (
	background = lipgloss.Color("#0F1418")
	outline    = lipgloss.Color("#3E484F")
)

func renderLayout(width, height int) string {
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

	bar := lipgloss.NewStyle().Background(background).Width(width).Height(1).Render("")
	left := emptyPanel(leftWidth, bodyHeight, outline)
	right := emptyPanel(rightWidth, bodyHeight, outline)
	gap := lipgloss.NewStyle().Background(background).Width(1).Height(bodyHeight).Render("")
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, gap, right)
	content := lipgloss.JoinVertical(lipgloss.Left, bar, body, bar)

	return canvas.Render(content)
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
