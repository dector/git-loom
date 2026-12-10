package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/internal/history"
	"github.com/dector/git-loom/internal/repository"
	"github.com/dector/git-loom/pkg/vcp"
)

type panelFocus int

const (
	focusLog panelFocus = iota
	focusFiles
	focusDetails
)

type CloseRequestedMsg struct{}

type Model struct {
	renderCache                      *renderCache
	width, height                    int
	repository, revision             string
	openRepo                         repository.Opener
	readInfo                         func(context.Context) (repository.Info, error)
	discoverWrites                   func(context.Context) (repository.WriteActions, error)
	readUpstream, fetchUpstream      repository.UpstreamCheck
	upstreamChecking                 bool
	ahead, behind                    int
	upstreamLoading                  bool
	spinnerFrame                     int
	spinnerGeneration                uint64
	refreshRequestID                 uint64
	viewContext                      context.Context
	cancelView                       context.CancelFunc
	workingContext                   context.Context
	cancelWorking                    context.CancelFunc
	history                          history.Reader
	historyGeneration                uint64
	fileReader                       vcp.FileReader
	stageFiles, unstageFiles         repository.Stager
	entries                          []logEntry
	selected, offset                 int
	pendingG                         [3]bool
	prefix                           string
	pushBranch, pullBranch           repository.BranchSync
	gitRequested, gitAction          string
	gitRunning                       bool
	operations                       []operationRecord
	operationsGeneration             uint64
	operationsOpen                   bool
	operationsOffset                 int
	operationError                   string
	operationErrorUnread             bool
	operationErrorGeneration         uint64
	focus, contentOrigin             panelFocus
	helpOpen                         bool
	stasher                          repository.Stasher
	stashOpen                        bool
	stashDraft                       []rune
	stashCursor, stashFilesOffset    int
	stashFiles                       []fileChange
	stashError                       string
	markedPaths                      map[string]bool
	committer                        repository.Committer
	commitOpen, commitConfirm        bool
	commitAll, commitDraftLoaded     bool
	commitDraft                      []rune
	commitCursor                     int
	commitClearedDraft               []rune
	commitClearedCursor              int
	commitError                      string
	commitHooks                      int
	commitHooksError                 string
	commitFiles                      []repository.CommitFile
	commitFilesLoading               bool
	commitFilesError                 string
	commitFilesRequestID             uint64
	commitFilesOffset                int
	focusMode                        bool
	detailOffset                     int
	detailContent                    []detailLine
	detailKey                        detailContentKey
	detailPrepared                   bool
	detailSelectedFirst              int
	detailSelectedLast               int
	softWrap                         bool
	loading, done                    bool
	loadErr                          error
	workingStats                     fileStats
	workingClean                     bool
	files                            []fileChange
	filesGeneration                  uint64
	fileRows                         []fileRow
	fileRowsDirty                    bool
	fileColumns                      fileStatsColumns
	filesRevision                    string
	filesLoading                     bool
	filesErr                         error
	filesRequestID                   uint64
	cancelFiles                      context.CancelFunc
	fileDiffs                        *fileDiffProcessor
	fileSelected, fileOffset         int
	previewSelected                  int
	collapsed                        map[string]bool
	diffPath, diffRevision, diffText string
	diffLoading                      bool
	diffRequested                    bool
	diffErr                          error
	diffRequestID                    uint64
}

func New(parent context.Context, openRepo repository.Opener) (Model, error) {
	viewCtx, cancelView := context.WithCancel(parent)
	repo, err := openRepo(viewCtx)
	if err != nil {
		cancelView()
		return Model{}, err
	}
	repo.History = bindHistory(viewCtx, repo.History)
	if err := viewCtx.Err(); err != nil {
		cancelView()
		repo.History.Close()
		return Model{}, err
	}
	ctx, cancel := context.WithCancel(viewCtx)
	directory := repo.Directory
	if repo.ReadInfo == nil {
		directory = compactPath(directory)
	}
	m := Model{
		renderCache: &renderCache{},
		viewContext: viewCtx, cancelView: cancelView,
		workingContext: ctx, cancelWorking: cancel,
		repository: cleanText(directory), revision: cleanText(repo.Revision),
		openRepo: openRepo, fileReader: repo.Files,
		readInfo: repo.ReadInfo, discoverWrites: repo.DiscoverWrites,
		history: repo.History, loading: true, softWrap: true,
		readUpstream:     repo.ReadUpstream,
		upstreamChecking: repo.ReadUpstream != nil || repo.FetchUpstream != nil,
		upstreamLoading:  repo.FetchUpstream != nil,
		entries:          []logEntry{{subject: "· Uncommitted changes"}},
		filesLoading:     true,
	}
	m.applyWriteActions(repo.WriteActions)
	return m, nil
}

func (m Model) Init() tea.Cmd {
	if m.viewContext.Err() != nil {
		return nil
	}
	var spinner tea.Cmd
	if m.upstreamLoading {
		spinner = spinnerTick(m.spinnerGeneration)
	}
	return tea.Batch(m.loadBatch(), m.loadWorking(), m.checkUpstream(), m.loadInfo(), m.loadWriteActions(), spinner)
}

func (m *Model) loadFiles() tea.Cmd {
	revision := m.entries[m.selected].fullHash
	reader, requestID := m.fileReader, m.filesRequestID
	ctx, cancel := context.WithCancel(m.viewContext)
	m.cancelFiles = cancel
	return func() tea.Msg {
		defer cancel()
		result := readFileList(ctx, reader, revision)
		if ctx.Err() != nil {
			return nil
		}
		result.requestID = requestID
		return result
	}
}

func (m Model) loadFileStats() tea.Cmd {
	processor, revision, requestID := m.fileDiffs, m.filesRevision, m.filesRequestID
	paths := make([]string, len(m.files))
	for i, file := range m.files {
		paths[i] = file.path
	}
	return func() tea.Msg {
		stats := processor.processBatch(paths)
		if processor.ctx.Err() != nil {
			return nil
		}
		return fileStatsMsg{requestID: requestID, revision: revision, stats: stats}
	}
}

func (m Model) loadBatch() tea.Cmd {
	return func() tea.Msg {
		result := readHistoryBatch(m.viewContext, m.history)
		if m.viewContext.Err() != nil {
			return nil
		}
		result.generation = m.historyGeneration
		return result
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.viewContext != nil && m.viewContext.Err() != nil {
		return m, nil
	}
	if m.renderCache == nil {
		m.renderCache = &renderCache{}
	}
	refreshFiles := false
	var workingSnapshot *filesMsg
	wasBusy := m.upstreamLoading || m.gitRunning
	var commands []tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case spinnerTickMsg:
		if (m.upstreamLoading || m.gitRunning) && msg.generation == m.spinnerGeneration {
			m.spinnerFrame = (m.spinnerFrame + 1) % len(spinnerFrames)
			commands = append(commands, spinnerTick(m.spinnerGeneration))
		}
	case operationErrorExpiredMsg:
		if uint64(msg) == m.operationErrorGeneration {
			m.operationError = ""
		}
	case stagingMsg:
		m.gitRunning = false
		m.applyStagingStatus(msg)
		commands = append(commands, m.recordOperation(operationRecord{
			started: msg.started, action: msg.action, err: msg.err,
		}))
	case stashResultMsg:
		m.gitRunning = false
		commands = append(commands, m.recordOperation(operationRecord{
			started: msg.started, action: "git stash", output: msg.output, err: msg.err,
		}))
		if msg.err != nil {
			m.stashError = cleanText(msg.err.Error())
		} else {
			m.closeStash()
			m.markedPaths = nil
			m.fileRowsDirty = true
		}
		commands = append(commands, m.refreshRepository())
	case commitFilesMsg:
		if msg.requestID == m.commitFilesRequestID {
			m.commitFilesLoading = false
			m.commitFiles = msg.files
			if msg.hookErr != nil {
				m.commitHooksError = cleanText(msg.hookErr.Error())
			} else {
				m.commitHooks = msg.hooks
			}
			if msg.err != nil {
				m.commitFilesError = cleanText(msg.err.Error())
			}
		}
	case commitResultMsg:
		m.gitRunning = false
		output := msg.hash
		if msg.output != "" {
			if output != "" {
				output += "\n"
			}
			output += msg.output
		}
		commands = append(commands, m.recordOperation(operationRecord{
			started: msg.started, action: "git commit", output: output, err: msg.err,
		}))
		if msg.err != nil {
			m.commitError = cleanText(msg.err.Error())
			commands = append(commands, m.loadCommitFiles())
		} else {
			m.commitOpen = false
			m.commitDraft, m.commitCursor = nil, 0
			m.commitClearedDraft, m.commitClearedCursor = nil, 0
			if msg.draftErr != nil {
				commands = append(commands, m.recordOperation(operationRecord{
					started: msg.started, action: "clear commit draft", err: msg.draftErr,
				}))
			}
		}
		// Auto-staging may have changed the index even if committing failed.
		commands = append(commands, m.refreshRepository())
	case gitOperationMsg:
		m.gitRunning = false
		commands = append(commands, m.recordOperation(operationRecord{
			started: msg.started, action: "git " + msg.action, output: msg.output, err: msg.err,
		}))
		// Failed pulls can still change the working tree (for example, conflicts).
		commands = append(commands, m.refreshRepository())
		commands = append(commands, m.startUpstreamCheck())
	case repositoryInfoMsg:
		if msg.requestID == m.refreshRequestID {
			m.applyInfo(msg.info)
		}
	case writeActionsMsg:
		if msg.err != nil {
			commands = append(commands, m.recordOperation(operationRecord{
				started: msg.started, action: "discover remote capabilities", err: msg.err,
			}))
			break
		}
		m.applyWriteActions(msg.actions)
		if m.fetchUpstream != nil {
			commands = append(commands, m.startUpstreamCheck())
		}
	case upstreamMsg:
		m.upstreamChecking, m.upstreamLoading = false, false
		for _, record := range msg.Operations {
			commands = append(commands, m.recordOperation(operationRecord{
				started: record.Started, action: record.Action, output: record.Output, err: record.Err,
			}))
		}
		m.ahead, m.behind = msg.Ahead, msg.Behind
		if msg.afterFetch {
			commands = append(commands, m.refreshRepository())
		} else if m.fetchUpstream != nil {
			// Capability discovery may have finished during the initial cached read.
			commands = append(commands, m.startUpstreamCheck())
		}
	case repositoryRefreshMsg:
		if msg.requestID != m.refreshRequestID {
			if msg.repository.History != nil {
				msg.repository.History.Close()
			}
			break
		}
		if msg.err != nil {
			m.loadErr = msg.err
			// The refresh cancelled any initial working-tree load. Retry with
			// the current context and request ID, keeping the existing history.
			commands = append(commands, m.loadWorking())
			// A failed refresh keeps the displayed generation. Its previous
			// processor was cancelled when the refresh started, so rearm it.
			if m.fileDiffs != nil && m.fileDiffs.ctx.Err() != nil {
				m.fileDiffs = newFileDiffProcessor(m.viewContext, m.fileReader, m.filesRevision, m.files)
				commands = append(commands, m.loadFileStats())
				m.diffRequested = true
			}
			break
		}
		m.history.Close()
		m.history = msg.repository.History
		m.historyGeneration++
		m.fileReader = msg.repository.Files
		m.readUpstream = msg.repository.ReadUpstream
		// Discovered actions belong to the view, not a particular snapshot.
		if m.discoverWrites == nil {
			m.applyWriteActions(msg.repository.WriteActions)
		}
		if msg.repository.ReadInfo == nil {
			m.repository = cleanText(compactPath(msg.repository.Directory))
			m.revision = cleanText(msg.repository.Revision)
		} else if msg.info != nil {
			m.applyInfo(*msg.info)
		}
		m.replaceEntries(msg.batch.entries, msg.working)
		workingSnapshot = &msg.working
		m.loading, m.done, m.loadErr = false, msg.batch.done, msg.batch.err
		refreshFiles = true
	case workingMsg:
		if msg.requestID == m.refreshRequestID {
			entries := m.entries
			if m.hasWorkingRow() {
				entries = entries[1:]
			}
			m.replaceEntries(entries, msg.filesMsg)
			workingSnapshot = &msg.filesMsg
			refreshFiles = true
		}
	case diffMsg:
		if msg.requestID == m.diffRequestID {
			m.diffText, m.diffErr, m.diffLoading = msg.text, msg.err, false
		}
	case filesMsg:
		if msg.requestID == m.filesRequestID && msg.revision == m.filesRevision {
			m.files, m.filesErr, m.filesLoading = msg.files, msg.err, false
			if msg.revision == "" && msg.err == nil {
				m.pruneMarkedPaths()
			}
			m.filesGeneration++
			m.fileRowsDirty = true
			m.diffRequested = true
			if msg.err == nil {
				m.fileDiffs = msg.processor
				// A queued snapshot may outlive the refresh that cancelled it.
				if m.fileDiffs == nil || m.fileDiffs.ctx.Err() != nil {
					m.fileDiffs = newFileDiffProcessor(m.viewContext, m.fileReader, msg.revision, msg.files)
					if len(msg.files) > 0 {
						commands = append(commands, m.loadFileStats())
					}
				}
			}
		} else if msg.processor != nil && msg.processor != m.fileDiffs {
			msg.processor.cancel()
		}
	case fileStatsMsg:
		if msg.requestID == m.filesRequestID && msg.revision == m.filesRevision && len(msg.stats) == len(m.files) {
			for i, stats := range msg.stats {
				m.files[i].stats = stats
			}
			m.filesGeneration++
			m.fileRowsDirty = true
		}
	case batchMsg:
		if msg.generation != m.historyGeneration {
			break
		}
		m.entries = append(m.entries, msg.entries...)
		m.loading, m.done, m.loadErr = false, msg.done, msg.err
	case tea.PasteMsg:
		if m.stashOpen && !m.gitRunning {
			m.insertStashText(msg.String())
		} else if m.commitOpen && !m.commitConfirm && !m.gitRunning {
			m.insertCommitText(msg.String())
		}
	case tea.KeyPressMsg:
		if m.stashOpen {
			commands = append(commands, m.handleStashKey(msg))
			break
		}
		if m.commitOpen {
			commands = append(commands, m.handleCommitKey(msg))
			break
		}
		key := msg.String()
		if !m.gitRunning && !m.helpOpen && !m.operationsOpen && m.prefix == "" && m.selectedWorkingRow() {
			switch key {
			case "c", "C", "shift+c", "shift+C":
				commands = append(commands, m.openCommit(key != "c"))
			case "S", "shift+s", "shift+S":
				m.openStash()
			}
			if m.commitOpen || m.stashOpen {
				break
			}
		}
		var closeRequested bool
		inPrefix := m.prefix != ""
		stageKey := (m.stageFiles != nil || m.unstageFiles != nil) && !inPrefix && !m.helpOpen && !m.operationsOpen && m.focus == focusFiles && (msg.String() == " " || msg.String() == "space")
		refreshFiles, closeRequested = m.handleKey(msg.String())
		if stageKey {
			commands = append(commands, m.toggleStaging())
		}
		if m.gitRequested != "" {
			commands = append(commands, m.startGitOperation(m.gitRequested))
			m.gitRequested = ""
		}
		if msg.String() == "ctrl+r" && !inPrefix {
			commands = append(commands, m.refreshRepository())
			commands = append(commands, m.startUpstreamCheck())
		}
		if closeRequested {
			m.cancelView()
			return m, func() tea.Msg {
				m.history.Close()
				return CloseRequestedMsg{}
			}
		}
	}
	m.clampViewport()
	if len(m.entries) > 0 {
		revision := m.entries[m.selected].fullHash
		if revision != m.filesRevision || refreshFiles {
			if m.cancelFiles != nil {
				m.cancelFiles()
				m.cancelFiles = nil
			}
			if revision != m.filesRevision {
				m.fileSelected, m.fileOffset, m.collapsed = 0, 0, nil
				m.fileRowsDirty = true
				m.previewSelected = 0
				m.detailOffset = 0
				m.diffPath = ""
			}
			m.filesRevision, m.filesLoading, m.filesErr = revision, true, nil
			// Keep the previous list visible until its replacement arrives.
			m.filesRequestID++
			// A working snapshot can also be the displayed processor. Do not
			// cancel it if this update is adopting that same snapshot again.
			if m.fileDiffs != nil && (revision != "" || workingSnapshot == nil || m.fileDiffs != workingSnapshot.processor) {
				m.fileDiffs.cancel()
			}
			m.fileDiffs = nil
			m.diffRequested = true
			if revision == "" && workingSnapshot != nil {
				// Reuse the working totals snapshot, including its processed diffs.
				// The command owns its slice; later UI stats updates cannot race it.
				result := *workingSnapshot
				result.files = append([]fileChange(nil), result.files...)
				result.requestID = m.filesRequestID
				commands = append(commands, func() tea.Msg { return result })
			} else {
				commands = append(commands, m.loadFiles())
			}
		}
	} else {
		if m.cancelFiles != nil {
			m.cancelFiles()
			m.cancelFiles = nil
		}
		m.filesRequestID++
		if m.fileDiffs != nil {
			m.fileDiffs.cancel()
		}
		m.fileDiffs = nil
		if len(m.files) > 0 {
			m.filesGeneration++
			m.fileRowsDirty = true
		}
		m.files, m.filesErr, m.filesLoading = nil, nil, false
		m.filesRevision = ""
		m.diffPath = ""
		m.diffText, m.diffErr, m.diffLoading = "", nil, false
		m.diffRequestID++
	}
	m.prepareFileRows()
	m.clampFilesViewport()
	m.previewSelected = max(0, min(m.previewSelected, len(m.files)))
	path := m.diffPath
	if m.focus == focusLog {
		path = ""
	}
	if m.focus == focusFiles {
		path = ""
		rows := m.fileRows
		if !m.filesLoading && m.fileSelected < len(rows) && !rows[m.fileSelected].folder {
			path = rows[m.fileSelected].path
		}
	}
	if !m.filesLoading && (m.fileDiffs == nil || m.fileDiffs.files[path] == nil) {
		path = ""
	}
	if path != m.diffPath || m.diffRevision != m.filesRevision || refreshFiles || m.diffRequested {
		m.diffRequested = false
		m.detailOffset = 0
		m.diffPath, m.diffRevision = path, m.filesRevision
		m.diffText, m.diffErr, m.diffLoading = "", nil, path != "" && !m.filesLoading
		m.diffRequestID++
		if m.diffLoading {
			commands = append(commands, m.loadDiff())
		}
	}
	// Only one command may be in flight. Filling a tall viewport also loads
	// another batch without requiring an extra key press.
	if !m.loading && !m.done && m.selected+m.visibleEntries()+20 >= len(m.entries) {
		m.loading = true
		commands = append(commands, m.loadBatch())
	}
	m.clampDetailsViewport()
	busy := m.upstreamLoading || m.gitRunning
	if !wasBusy && busy {
		m.spinnerFrame = 0
		commands = append(commands, spinnerTick(m.spinnerGeneration))
	} else if wasBusy && !busy {
		m.spinnerGeneration++
	}
	return m, tea.Batch(commands...)
}

func (m Model) loadDiff() tea.Cmd {
	processor, path, requestID := m.fileDiffs, m.diffPath, m.diffRequestID
	return func() tea.Msg {
		_, result := processor.process(path)
		if processor.ctx.Err() != nil {
			return nil
		}
		result.requestID = requestID
		return result
	}
}

func (m *Model) clampFilesViewport() {
	rows := m.fileRows
	m.fileSelected = max(0, min(m.fileSelected, len(rows)-1))
	_, height := m.leftPanelHeights()
	visible := max(1, height-2)
	m.fileOffset = max(0, min(m.fileOffset, len(rows)-visible))
	if m.fileSelected < m.fileOffset {
		m.fileOffset = m.fileSelected
	}
	if m.fileSelected >= m.fileOffset+visible {
		m.fileOffset = m.fileSelected - visible + 1
	}
}

func (m Model) visibleEntries() int {
	logHeight, _ := m.leftPanelHeights()
	return max(1, logHeight-2)
}

// logRows includes a separate label line only when a commit has visible refs.
func (entry logEntry) logRows() int {
	if entry.fullHash != "" {
		for _, ref := range entry.refs {
			if ref != "HEAD" || showHeadTag {
				return 2
			}
		}
	}
	return 1
}

func (m *Model) clampViewport() {
	m.selected = max(0, min(m.selected, len(m.entries)-1))
	if len(m.entries) == 0 {
		m.offset = 0
		return
	}
	visible := m.visibleEntries()
	// Find the last viewport that fits whole entries, including the end label
	// when it fits alongside the final entry.
	lastOffset := len(m.entries) - 1
	used := min(visible, m.entries[lastOffset].logRows())
	if m.done && m.loadErr == nil && m.commitCount() > 0 && used < visible {
		used++
	}
	for lastOffset > 0 && used+m.entries[lastOffset-1].logRows() <= visible {
		lastOffset--
		used += m.entries[lastOffset].logRows()
	}
	m.offset = max(0, min(m.offset, lastOffset, m.selected))
	used = 0
	for i := m.offset; i <= m.selected; i++ {
		used += min(visible, m.entries[i].logRows())
	}
	for used > visible && m.offset < m.selected {
		used -= min(visible, m.entries[m.offset].logRows())
		m.offset++
	}
	if m.selected == len(m.entries)-1 {
		m.offset = max(m.offset, lastOffset)
	}
}

func (m Model) View() tea.View {
	view := tea.NewView(renderLayout(m))
	if m.commitOpen {
		view.Content, view.Cursor = renderCommitDialog(m, view.Content)
	} else if m.stashOpen {
		view.Content, view.Cursor = renderStashDialog(m, view.Content)
	}
	return view
}
