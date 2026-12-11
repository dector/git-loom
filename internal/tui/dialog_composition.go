package tui

import (
	"image"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Like Lip Gloss Canvas, but without terminal dirty tracking: this buffer is
// only used to assemble a View string.
type dialogScreen struct{ *uv.Buffer }

func (dialogScreen) WidthMethod() uv.WidthMethod { return ansi.GraphemeWidth }

type dialogBackdrop struct {
	text  string
	size  sizeKey
	cells *uv.Buffer

	band          *uv.Buffer
	top           int
	before, after string
}

func composeDialog(cache *dialogBackdrop, size sizeKey, behind, dialog string, x, y int) string {
	layer := lipgloss.NewLayer(dialog)
	bounds := image.Rect(x, y, x+layer.Width(), y+layer.Height())
	screen := image.Rect(0, 0, size.width, size.height)
	if cache == nil || bounds.Empty() || !bounds.In(screen) {
		return composeDialogCanvas(size, behind, layer, x, y)
	}
	if cache.cells == nil || cache.size != size || cache.text != behind {
		back := lipgloss.NewLayer(behind)
		backBounds := image.Rect(0, 0, back.Width(), back.Height())
		if backBounds != screen {
			return composeDialogCanvas(size, behind, layer, x, y)
		}
		if cache.cells == nil || cache.size != size {
			*cache = dialogBackdrop{size: size, cells: uv.NewBuffer(size.width, size.height)}
		}
		cache.text, cache.top = behind, -1
		back.Draw(dialogScreen{cache.cells}, backBounds)
	}
	// Use full-width rows in the band: overlaying half a wide backdrop
	// grapheme also affects the cell just outside the dialog's border.
	height := bounds.Dy()
	if cache.band == nil || cache.band.Height() != height {
		cache.band = uv.NewBuffer(size.width, height)
		cache.top = -1
	}
	// The cell renderer emits independently styled rows. Keep the encoded
	// rows outside the dialog so typing doesn't serialize them again.
	if cache.top != y {
		cache.top = y
		cache.before, cache.after = "", ""
		if y > 0 {
			cache.before = uv.TrimSpace(uv.Lines(cache.cells.Lines[:y]).Render()) + "\n"
		}
		if y+height < size.height {
			cache.after = "\n" + uv.TrimSpace(uv.Lines(cache.cells.Lines[y+height:]).Render())
		}
	}
	for i, line := range cache.band.Lines {
		copy(line, cache.cells.Lines[y+i])
	}
	layer.Draw(dialogScreen{cache.band}, bounds.Sub(image.Pt(0, y)))
	return cache.before + uv.TrimSpace(cache.band.Render()) + cache.after
}

func composeDialogCanvas(size sizeKey, behind string, layer *lipgloss.Layer, x, y int) string {
	canvas := lipgloss.NewCanvas(size.width, size.height)
	canvas.Compose(lipgloss.NewCompositor(lipgloss.NewLayer(behind), layer.X(x).Y(y).Z(1)))
	return canvas.Render()
}
