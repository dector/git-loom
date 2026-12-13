package tui

import (
	"context"
	"errors"
	"sync"

	"github.com/dector/git-loom/pkg/vcp"
)

type diffMsg struct {
	requestID uint64
	text      string
	syntax    map[int][]diffSyntaxSpan
	err       error
}

const fileDiffWorkers = 4

// A processor belongs to one file-list snapshot. Its entries are
// fixed at construction, so concurrent stats/preview commands can share them.
// Navigation replaces commit processors; refresh replaces the working processor.
// Keep the formatted result, not the source contents and diff chunks as well.
type fileDiffProcessor struct {
	ctx      context.Context
	cancel   context.CancelFunc
	reader   vcp.FileReader
	revision string
	files    map[string]*processedFileDiff
	slots    chan struct{}
}

type processedFileDiff struct {
	once    sync.Once
	stats   fileStats
	preview diffMsg
}

func newFileDiffProcessor(ctx context.Context, reader vcp.FileReader, revision string, files []fileChange) *fileDiffProcessor {
	ctx, cancel := context.WithCancel(ctx)
	processor := &fileDiffProcessor{ctx: ctx, cancel: cancel, reader: reader, revision: revision, files: make(map[string]*processedFileDiff, len(files)), slots: make(chan struct{}, fileDiffWorkers)}
	for _, file := range files {
		processor.files[file.path] = &processedFileDiff{}
	}
	return processor
}

func (p *fileDiffProcessor) process(path string) (fileStats, diffMsg) {
	if err := p.ctx.Err(); err != nil {
		return fileStats{unavailable: true}, diffMsg{err: err}
	}
	entry := p.files[path]
	if entry == nil {
		return fileStats{unavailable: true}, diffMsg{err: errors.New("file is not in the current file list")}
	}
	entry.once.Do(func() {
		// Preview requests share the same concurrency limit as batch workers.
		select {
		case p.slots <- struct{}{}:
			defer func() { <-p.slots }()
			entry.stats, entry.preview = processFileDiff(p.ctx, p.reader, p.revision, path)
		case <-p.ctx.Done():
			entry.stats, entry.preview = fileStats{unavailable: true}, diffMsg{err: p.ctx.Err()}
		}
	})
	return entry.stats, entry.preview
}

// Each worker writes a separate result index. Return only after all workers
// finish so callers never observe a partially updated stats slice.
func (p *fileDiffProcessor) processBatch(paths []string) []fileStats {
	stats := make([]fileStats, len(paths))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(fileDiffWorkers, len(paths)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range jobs {
				if p.ctx.Err() != nil {
					return
				}
				stats[i], _ = p.process(paths[i])
			}
		}()
	}
feed:
	for i := range paths {
		select {
		case jobs <- i:
		case <-p.ctx.Done():
			break feed
		}
	}
	close(jobs)
	workers.Wait()
	return stats
}

func processFileDiff(ctx context.Context, reader vcp.FileReader, revision, path string) (fileStats, diffMsg) {
	diff, err := reader.DiffFile(ctx, revision, path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	if err != nil {
		return fileStats{unavailable: true}, diffMsg{err: err}
	}
	text := cleanMessage(diff.Patch)
	if text == "" {
		text = "No changes"
	}
	return fileStats{added: diff.Added, removed: diff.Removed, binary: diff.Binary}, diffMsg{text: text}
}
