package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// Model copies share this cache. Source slices are immutable snapshots (entries
// may also be appended), so retaining their first pointer and length is enough.
// Typed pointers keep the old snapshot alive, preventing address reuse.
type sliceKey[T any] struct {
	first  *T
	length int
}

func snapshotKey[T any](items []T) sliceKey[T] {
	if len(items) == 0 {
		return sliceKey[T]{}
	}
	return sliceKey[T]{&items[0], len(items)}
}

type renderedPanel struct {
	text string
	rows []string
}

type panelCache[K comparable] struct {
	valid bool
	key   K
	panel renderedPanel
}

func (c *panelCache[K]) get(key K, render func() string) renderedPanel {
	if !c.valid || c.key != key {
		text := render()
		if !c.valid || text != c.panel.text {
			c.panel = renderedPanel{text, strings.Split(text, "\n")}
		}
		c.key, c.valid = key, true
	}
	return c.panel
}

type sizeKey struct{ width, height int }
type topBarKey struct {
	width                        int
	repository, revision, action string
	ahead, behind, frame         int
	running, fetching, unread    bool
}
type bottomBarKey struct {
	width, selected, entries                       int
	focus                                          panelFocus
	preview, help, operations, loading, loadFailed bool
	loadError, prefix, operationError              string
}
type logPanelKey struct {
	sizeKey
	entries                                          sliceKey[logEntry]
	selected, offset                                 int
	focused, loading, done, loadFailed, workingClean bool
	workingStats                                     fileStats
	ages                                             string
}
type filesPanelKey struct {
	sizeKey
	rows                     sliceKey[fileRow]
	columns                  fileStatsColumns
	selected, offset         int
	focused, loading, failed bool
	errorText                string
}
type detailsPanelKey struct {
	sizeKey
	lines             sliceKey[detailLine]
	offset            int
	focused, softWrap bool
}
type helpPanelKey struct {
	sizeKey
	focus   panelFocus
	actions helpActions
}
type layoutKey struct {
	sizeKey
	top, bottom, log, files, right string
	focusMode                      bool
}

// Keep two row variants per slot (selected and unselected). A long scroll
// replaces distant rows instead of retaining strings for the entire history.
const commitRowSlots = 512

type commitRowKey struct {
	index    int
	selected bool
}

type cachedCommitRows struct {
	index int
	age   string
	rows  [2]string
}

type commitRowCache struct {
	entries sliceKey[logEntry]
	width   int
	rows    map[commitRowKey]cachedCommitRows
}

func (c *commitRowCache) prepare(entries sliceKey[logEntry], width int) {
	if c.entries != entries || c.width != width {
		*c = commitRowCache{entries: entries, width: width}
	}
}

func (c *commitRowCache) get(key commitRowKey, age string, render func() [2]string) [2]string {
	slot := commitRowKey{key.index % commitRowSlots, key.selected}
	if cached, ok := c.rows[slot]; ok && cached.index == key.index && cached.age == age {
		return cached.rows
	}
	rows := render()
	if c.rows == nil {
		c.rows = make(map[commitRowKey]cachedCommitRows)
	}
	c.rows[slot] = cachedCommitRows{key.index, age, rows}
	return rows
}

type renderCache struct {
	top        panelCache[topBarKey]
	bottom     panelCache[bottomBarKey]
	log        panelCache[logPanelKey]
	commitRows commitRowCache
	files      panelCache[filesPanelKey]
	details    panelCache[detailsPanelKey]
	help       panelCache[helpPanelKey]
	small      panelCache[sizeKey]
	assembled  panelCache[layoutKey]
	dialog     dialogBackdrop
	gap        string
}

func renderError(err error) string {
	if err == nil {
		return ""
	}
	return cleanText(err.Error())
}

func (c *renderCache) logPanel(width, height int, m Model) renderedPanel {
	now := time.Now()
	var ages strings.Builder
	// Use the actual displayed ages, not a clock bucket: each commit crosses
	// its relative-time boundary at a different instant.
	if width-2 >= 24 {
		end := min(len(m.entries), m.offset+max(0, height-2))
		for i := m.offset; i < end; i++ {
			if m.entries[i].fullHash != "" {
				ages.WriteString(relativeTime(now, m.entries[i].when))
				ages.WriteByte(0)
			}
		}
	}
	key := logPanelKey{sizeKey{width, height}, snapshotKey(m.entries), m.selected, m.offset,
		m.focus == focusLog, m.loading, m.done, m.loadErr != nil, m.workingClean, m.workingStats, ages.String()}
	return c.log.get(key, func() string { return commitPanelAt(width, height, m, now) })
}

func (c *renderCache) filesPanel(width, height int, m Model) renderedPanel {
	key := filesPanelKey{sizeKey{width, height}, snapshotKey(m.fileRows), m.fileColumns,
		m.fileSelected, m.fileOffset, m.focus == focusFiles, m.filesLoading, m.filesErr != nil, renderError(m.filesErr)}
	return c.files.get(key, func() string { return filesPanel(width, height, m) })
}

func (c *renderCache) detailPanel(width, height int, m Model) renderedPanel {
	key := detailsPanelKey{sizeKey{width, height}, snapshotKey(m.detailContent), m.detailOffset, m.focus == focusDetails, m.softWrap}
	return c.details.get(key, func() string { return detailPanel(width, height, m) })
}

func (c *renderCache) helpPanel(width, height int, m Model) renderedPanel {
	actions := helpActions{
		stage: m.stageFiles != nil || m.unstageFiles != nil, commit: m.committer != nil, stash: m.stasher != nil,
		fetch: m.fetchUpstream != nil, push: m.pushBranch != nil, pull: m.pullBranch != nil,
	}
	return c.help.get(helpPanelKey{sizeKey{width, height}, m.focus, actions}, func() string {
		return helpPanel(width, height, m.focus, actions)
	})
}

func (c *renderCache) layout(m Model) string {
	width, height := m.width, m.height
	bodyHeight := height - 2
	top := c.top.get(topBarKey{width, m.repository, m.revision, m.gitAction, m.ahead, m.behind,
		m.spinnerFrame, m.gitRunning, m.upstreamLoading, m.operationErrorUnread}, func() string { return renderTopBar(width, m) })
	bottom := c.bottom.get(bottomBarKey{width, m.selected, len(m.entries), m.focus, m.previewFileList(),
		m.helpOpen, m.operationsOpen, m.loading, m.loadErr != nil, renderError(m.loadErr), m.prefix, m.operationError},
		func() string { return renderBottomBar(width, m) })
	rightModel := m
	if m.operationsOpen {
		rightModel.detailOffset, rightModel.focus = m.operationsOffset, focusDetails
	}
	var log, files, right renderedPanel
	if m.focusMode {
		switch {
		case m.helpOpen:
			right = c.helpPanel(width, bodyHeight, m)
		case m.operationsOpen:
			right = c.detailPanel(width, bodyHeight, rightModel)
		case m.focus == focusLog:
			right = c.logPanel(width, bodyHeight, m)
		case m.focus == focusFiles:
			right = c.filesPanel(width, bodyHeight, m)
		default:
			right = c.detailPanel(width, bodyHeight, m)
		}
	} else {
		leftWidth := max(2, (width-1)/2)
		rightWidth := width - 1 - leftWidth
		logHeight, filesHeight := m.leftPanelHeights()
		log = c.logPanel(leftWidth, logHeight, m)
		files = c.filesPanel(leftWidth, filesHeight, m)
		if m.helpOpen {
			right = c.helpPanel(rightWidth, bodyHeight, m)
		} else {
			right = c.detailPanel(rightWidth, bodyHeight, rightModel)
		}
	}
	key := layoutKey{sizeKey{width, height}, top.text, bottom.text, log.text, files.text, right.text, m.focusMode}
	return c.assembled.get(key, func() string {
		// Finished panels already have exact dimensions and explicit cell styles.
		// Concatenate their rows without measuring or restyling the full screen.
		var out strings.Builder
		out.Grow(len(top.text) + len(bottom.text) + len(log.text) + len(files.text) + len(right.text) + bodyHeight*24)
		out.WriteString(top.text)
		out.WriteByte('\n')
		if m.focusMode {
			out.WriteString(right.text)
		} else {
			if c.gap == "" {
				c.gap = lipgloss.NewStyle().Background(background).Render(" ")
			}
			for row := 0; row < bodyHeight; row++ {
				if row > 0 {
					out.WriteByte('\n')
				}
				if row < len(log.rows) {
					out.WriteString(log.rows[row])
				} else {
					out.WriteString(files.rows[row-len(log.rows)])
				}
				out.WriteString(c.gap)
				out.WriteString(right.rows[row])
			}
		}
		out.WriteByte('\n')
		out.WriteString(bottom.text)
		return out.String()
	}).text
}
