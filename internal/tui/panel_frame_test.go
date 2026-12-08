package tui

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// frameCell records effective terminal attributes, including those on spaces.
// A wide grapheme has an empty continuation cell. No terminal defaults are
// assumed: default colors deliberately differ from explicit #202020.
type frameCell struct {
	Text, FG, BG string
	Attr         uint16
}

func frameCells(t *testing.T, text string) [][]frameCell {
	t.Helper()
	rows := [][]frameCell{{}}
	pen := frameCell{}
	var state byte
	for len(text) > 0 {
		seq, width, n, next := ansi.DecodeSequence(text, state, nil)
		if n == 0 {
			t.Fatal("ANSI decoder made no progress")
		}
		text, state = text[n:], next
		switch {
		case seq == "\n":
			rows = append(rows, nil)
		case strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m"):
			params := strings.Split(seq[2:len(seq)-1], ";")
			for i := 0; i < len(params); i++ {
				code := 0
				if params[i] != "" {
					var err error
					code, err = strconv.Atoi(params[i])
					if err != nil {
						t.Fatalf("unsupported SGR %q", seq)
					}
				}
				switch code {
				case 0:
					pen = frameCell{}
				case 1, 2, 3, 4, 5, 7, 8, 9:
					pen.Attr |= 1 << (code - 1)
				case 22:
					pen.Attr &^= 3
				case 23, 24, 25, 27, 28, 29:
					pen.Attr &^= 1 << (code - 21)
				case 39:
					pen.FG = ""
				case 49:
					pen.BG = ""
				case 38, 48:
					if i+2 >= len(params) {
						t.Fatalf("incomplete SGR %q", seq)
					}
					end := i + 3
					if params[i+1] == "2" {
						end = i + 5
					} else if params[i+1] != "5" {
						t.Fatalf("unsupported color %q", seq)
					}
					if end > len(params) {
						t.Fatalf("incomplete color %q", seq)
					}
					color := strings.Join(params[i+1:end], ";")
					if code == 38 {
						pen.FG = color
					} else {
						pen.BG = color
					}
					i = end - 1
				default:
					switch {
					case code >= 30 && code <= 37 || code >= 90 && code <= 97:
						pen.FG = fmt.Sprint(code)
					case code >= 40 && code <= 47 || code >= 100 && code <= 107:
						pen.BG = fmt.Sprint(code)
					default:
						t.Fatalf("unsupported SGR %q", seq)
					}
				}
			}
		case width > 0:
			cell := pen
			cell.Text = seq
			row := len(rows) - 1
			rows[row] = append(rows[row], cell)
			cell.Text = ""
			for j := 1; j < width; j++ {
				rows[row] = append(rows[row], cell)
			}
		case seq != "" && seq[0] >= 0x20 && seq[0] != 0x7f:
			row := len(rows) - 1
			x := len(rows[row]) - 1
			for x >= 0 && rows[row][x].Text == "" {
				x--
			}
			if x < 0 {
				t.Fatalf("orphan zero-width grapheme %q", seq)
			}
			rows[row][x].Text += seq
		default:
			t.Fatalf("unsupported terminal sequence %q", seq)
		}
	}
	return rows
}

func assertFrameCells(t *testing.T, got, want string) {
	t.Helper()
	a, b := frameCells(t, got), frameCells(t, want)
	if len(a) != len(b) {
		t.Fatalf("height: got %d, want %d", len(a), len(b))
	}
	for y := range b {
		if len(a[y]) != len(b[y]) {
			t.Fatalf("row %d width: got %d, want %d", y, len(a[y]), len(b[y]))
		}
		for x := range b[y] {
			if a[y][x] != b[y][x] {
				t.Fatalf("cell (%d,%d): got %+v, want %+v", x, y, a[y][x], b[y][x])
			}
		}
	}
}

// This is the original full-style frame, intentionally independent of the
// optimized helper. Rows supplied by callers already have exact inner width.
func originalPanelFrame(width, height int, rows []string, focused bool) string {
	return lipgloss.NewStyle().Border(panelBorder(focused)).
		BorderForeground(panelOutline(focused)).BorderBackground(background).
		Background(background).Width(width).Height(height).Render(strings.Join(rows, "\n"))
}

func TestPanelFrameMatchesLipGloss(t *testing.T) {
	for _, width := range []int{2, 3, 4, 5, 12, 60} {
		for _, height := range []int{2, 3, 4, 8} {
			for _, focused := range []bool{false, true} {
				for _, content := range []string{"empty", "short", "full"} {
					name := fmt.Sprintf("%dx%d/focus%t/%s", width, height, focused, content)
					t.Run(name, func(t *testing.T) {
						innerWidth := width - 2
						count := 0
						if content == "short" && height > 2 {
							count = 1
						}
						if content == "full" {
							count = height - 2
						}
						var rows []string
						for i := 0; i < count; i++ {
							bg := background
							if i%2 == 0 {
								bg = lipgloss.Color("#303030")
							}
							text := ""
							switch i % 3 {
							case 0:
								chip := ansi.NewStyle().ForegroundColor(background).BackgroundColor(lipgloss.Color("#38BDF8")).Bold()
								restore := ansi.NewStyle().Normal().DefaultForegroundColor().BackgroundColor(bg)
								text = chip.String() + " trunk " + restore.String() + " 界 e\u0301 🐈"
							case 1:
								text = ansi.NewStyle().ForegroundColor(lipgloss.Color("#98C379")).String() + "界 e\u0301 🐈" + ansi.NewStyle().DefaultForegroundColor().String()
								// Every third row is explicitly blank, not merely missing.
							}
							row := lipgloss.NewStyle().Background(bg).
								Width(innerWidth).MaxWidth(innerWidth).Height(1).MaxHeight(1).
								Render(ansi.Truncate(text, innerWidth, "…"))
							if ansi.StringWidth(row) != innerWidth {
								t.Fatalf("fixture width: got %d, want %d", ansi.StringWidth(row), innerWidth)
							}
							rows = append(rows, row)
						}
						got := renderPanelFrame(width, height, rows, focused)
						assertFrameCells(t, got, originalPanelFrame(width, height, rows, focused))
						cells := frameCells(t, got)
						if len(cells) != max(3, height) {
							t.Fatalf("height: got %d, want %d", len(cells), max(3, height))
						}
						for y, row := range cells {
							if len(row) != width {
								t.Fatalf("row %d width: got %d, want %d", y, len(row), width)
							}
							for x, cell := range row {
								if y == 0 || y == height-1 || x == 0 || x == width-1 || y > len(rows) {
									if cell.BG != "2;32;32;32" {
										t.Fatalf("blank/border cell (%d,%d) background = %q", x, y, cell.BG)
									}
								}
							}
						}
					})
				}
			}
		}
	}
}

func BenchmarkPanelFrame(b *testing.B) {
	for _, size := range [][2]int{{160, 44}, {240, 70}} {
		width, height := size[0], size[1]
		rows := make([]string, height-2)
		for i := range rows {
			bg := background
			if i == 1 {
				bg = lipgloss.Color("#303030")
			}
			rows[i] = lipgloss.NewStyle().Background(bg).Foreground(lipgloss.Color("#B0B0B0")).
				Width(width - 2).Render("● abc1234 A commit with a short subject 界")
		}
		for _, renderer := range []struct {
			name  string
			frame func(int, int, []string, bool) string
		}{{"lipgloss", originalPanelFrame}, {"direct", renderPanelFrame}} {
			b.Run(fmt.Sprintf("%dx%d/%s", width, height, renderer.name), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					_ = renderer.frame(width, height, rows, true)
				}
			})
		}
	}
}

func TestPanelFrameCellDecoder(t *testing.T) {
	// Ensure an SGR reset on a space is not silently treated as #202020.
	cells := frameCells(t, "\x1b[48;2;32;32;32m \x1b[0m ")
	if cells[0][0].BG != "2;32;32;32" || cells[0][1].BG != "" {
		t.Fatalf("space backgrounds lost: %+v", cells)
	}
	// A combining mark after an SGR boundary still belongs to the prior cell.
	cells = frameCells(t, "e\x1b[1m\u0301界🐈")
	if len(cells[0]) != 5 || cells[0][0].Text != "e\u0301" || cells[0][2].Text != "" || cells[0][4].Text != "" {
		t.Fatalf("grapheme cells: %+v", cells)
	}
}

func panelFrameFixture() (Model, time.Time) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	m := Model{done: true, softWrap: true, selected: 1,
		entries: []logEntry{
			{subject: "· Uncommitted changes"},
			{hash: "abc1234", fullHash: "abc1234full", graph: "*", refs: []string{"HEAD", "trunk", "origin/trunk", "topic"}, subject: "界 e\u0301 fix 🐈", when: now.Add(-2 * time.Hour), isHead: true},
			{hash: "def5678", fullHash: "def5678full", graph: "| *", refs: []string{"topic"}, subject: "short", when: now.Add(-time.Minute), localOnly: true},
		},
		detailContent: []detailLine{
			{text: "diff --git a/界 b/界", color: "#B0B0B0", bold: true},
			{text: "+selected e\u0301 🐈", color: "#98C379", selected: true},
			{text: "continued 界 text", color: "#87929A", continuation: true},
			{text: "-old", color: "#E06C75"},
			{text: " ", color: "#B0B0B0"},
			{text: "tail", color: "#B0B0B0"},
		},
	}
	return m, now
}

// Digests were captured from the pre-optimization commitPanelAt/detailPanel.
// Hash effective terminal cells, not escape spellings, to permit equivalent
// ANSI serialization. Keep this table fixed when changing framing code.
func TestPanelFrameFullPanelBaseline(t *testing.T) {
	baselines := map[string]string{
		"commit/w3/focusfalse":  "d70185622ff7da28da88358a5af974c1003130cdb758f8bcf0412371ca6ca014",
		"detail/w3/focusfalse":  "9f01092acf39efe0ec62449ad5e4d5fec83d49e7be022d34d6f4572c3bf8637d",
		"commit/w3/focustrue":   "c5502c23fec8214e8bf7172242fce8c5214df077ad46479aa6cd7ccc99baa352",
		"detail/w3/focustrue":   "6c1573baedd55200d1d5aa60c45050f7e5eff6eaead9e4e7cee21efd724845ee",
		"commit/w5/focusfalse":  "09d4c5c346ea6a311222c041df049256a18942505cd0529a88b157f18d4b34da",
		"detail/w5/focusfalse":  "44f30426dff93d534e4cd735994639b3b74aa2a470fe56a9aa77829c05f4aec1",
		"commit/w5/focustrue":   "e700cc999c72f409b864d59d304f779e01c617ef8c73503f472fd34d1f915d33",
		"detail/w5/focustrue":   "b70bd1c0fbe27cefa41c3114e669ff3916820f861cde71ad47cbaec645e35abd",
		"commit/w18/focusfalse": "30a1cfdab77c75ad1afd19392d7a8e6d2d4929f5e30f9f928c903ab098b6d174",
		"detail/w18/focusfalse": "026efe1675adeb5165360b3ef520fca5eeb0e3d88a6cc31e87af8b6e8db01bc0",
		"commit/w18/focustrue":  "52305b01acb8a8ee3a0e1416696c6d9e6f07f24d4ba2c3785ecdc0b82a1b2e76",
		"detail/w18/focustrue":  "372ed1c2a186298aaa9d5a36d982f10cd854adf8e19bcaaf3263ad1de21b45f4",
		"commit/w60/focusfalse": "16543d64c23a1edf81bc23a8a61974553c52b308ceedc693613de3c865d1b140",
		"detail/w60/focusfalse": "9ee60d42ede4540eb56090fe4dd2d2113e3a88f8ae0b7df7447d6bad2899799d",
		"commit/w60/focustrue":  "242ef89dc024215486c194afa40eeadb6345e6c21df67511f71fdbb9e19c5a28",
		"detail/w60/focustrue":  "d10cecfba929e81290a8f0e52d73622c13500ab896d2ea211161d88aaa70babd",
	}
	for _, width := range []int{3, 5, 18, 60} {
		for _, focused := range []bool{false, true} {
			for _, kind := range []string{"commit", "detail"} {
				name := fmt.Sprintf("%s/w%d/focus%t", kind, width, focused)
				t.Run(name, func(t *testing.T) {
					m, now := panelFrameFixture()
					m.focus = focusFiles
					if focused {
						if kind == "commit" {
							m.focus = focusLog
						} else {
							m.focus = focusDetails
						}
					}
					var output string
					if kind == "commit" {
						output = commitPanelAt(width, 7, m, now)
					} else {
						m.detailOffset = 1
						output = detailPanel(width, 7, m)
					}
					digest := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%#v", frameCells(t, output)))))
					want, ok := baselines[name]
					if !ok {
						t.Fatalf("BASELINE %s %s", name, digest)
					}
					if digest != want {
						t.Fatalf("terminal cell baseline changed: got %s, want %s", digest, want)
					}
				})
			}
		}
	}
}
