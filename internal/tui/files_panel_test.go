package tui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
)

func TestFilesPanelCellBaseline(t *testing.T) {
	rows := []fileRow{
		{name: "src", folder: true, collapsed: true, hidden: 8, partial: true},
		{name: "界 e\u0301.go", status: "M", marked: true, stats: fileStats{added: 15, removed: 2}},
		{name: "plain.go", status: "A", staged: true, stats: fileStats{pending: true}},
	}
	base := Model{focus: focusFiles, fileRows: rows, fileSelected: 1, fileColumns: fileStatsColumns{added: 3, removed: 2}}
	// Effective terminal cells from the original Lip Gloss frame, including
	// attributes on blank cells. ANSI's exact escape spellings may differ.
	for _, tc := range []struct {
		name          string
		width, height int
		change        func(*Model)
		want          string
	}{
		{"focused", 48, 8, nil, "c9d2600a9db4d88d560f3befeb6367decb7e91cf6434ace4dfd70720ec8ee665"},
		{"unfocused", 48, 8, func(m *Model) { m.focus = focusLog }, "a1d60847b4b20a22f11f239c7935d4bd25721a161d0aa535bcefcefa87a16ab0"},
		{"selection moved", 48, 8, func(m *Model) { m.fileSelected = 2; m.fileOffset = 1 }, "fbe2f65cb2b81f3a6643f5f52c87b92988705aab5091fd98b9836e5763af98b3"},
		{"commit files", 48, 8, func(m *Model) { m.filesRevision = "abc" }, "818d0e6352e0043d1b4089074cea65ffe57c292a04868852600c5d6fdb629e32"},
		{"narrow", 12, 6, nil, "cc761091ecfcc85a8c86c26dc2b1ed1ad81884e054eed4df838046dd5438b33a"},
		{"one inner cell", 3, 5, nil, "ae3897f03e4176c5d345217e5615ea9763e72556ee32e1f5591fff1cdbbde55a"},
		{"minimum frame", 12, 2, nil, "d15a91aa62e3ca74ce88a91a9b1694dc54c52fb7bca36d3f897f26938c057938"},
		{"empty", 30, 5, func(m *Model) { m.fileRows = nil }, "5ba6bb1f0eab12dc3e744544e16f77987b2d6744d7ef2e436ca11d7b93a3f54b"},
		{"loading", 30, 5, func(m *Model) { m.fileRows = nil; m.filesLoading = true }, "9f19e8b3ca3c4f49648aa0068f22a6b99f9cf105c8b183dcfa2f2d2ba358c1a4"},
		{"error", 30, 5, func(m *Model) { m.filesErr = errors.New("files unavailable") }, "00090e80f6afc3e925119ffcf2eff65d768f77e1b5a3e9110e5fb7eb7aaf1381"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := base
			if tc.change != nil {
				tc.change(&m)
			}
			cells := frameCells(t, filesPanel(tc.width, tc.height, m))
			got := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%#v", cells))))
			if got != tc.want {
				t.Errorf("terminal cell baseline changed: got %s, want %s", got, tc.want)
			}
		})
	}
}

func BenchmarkFilesNavigation(b *testing.B) {
	for _, size := range []sizeKey{{160, 44}, {240, 70}} {
		b.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(b *testing.B) {
			m := renderFixture()
			m.width, m.height = size.width, size.height
			m.focus, m.renderCache = focusFiles, &renderCache{}
			m.files = nil
			for i := range 20 {
				m.files = append(m.files, fileChange{path: fmt.Sprintf("internal/package%02d/component%03d.go", i/10, i), status: "M", stats: fileStats{added: i + 1, removed: i / 2}})
			}
			m.fileRowsDirty = true
			m.prepareFileRows()
			m.clampDetailsViewport()
			renderLayout(m)
			b.ReportAllocs()
			for b.Loop() {
				m.fileSelected = (m.fileSelected + 1) % 10
				renderLayout(m)
			}
		})
	}
}
