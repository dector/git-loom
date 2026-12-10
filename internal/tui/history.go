package tui

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dector/git-loom/internal/history"
)

// A refresh can produce a reader whose message the host never delivers. Bind
// it at creation so closing the view also closes those unclaimed readers.
func bindHistory(ctx context.Context, reader history.Reader) history.Reader {
	closeReader := sync.OnceFunc(reader.Close)
	return boundHistory{Reader: reader, closeReader: closeReader, stop: context.AfterFunc(ctx, closeReader)}
}

type boundHistory struct {
	history.Reader
	closeReader func()
	stop        func() bool
}

func (h boundHistory) Close() {
	h.stop()
	h.closeReader()
}

type logEntry struct {
	hash, subject     string
	refs              []string
	fullHash, message string
	when              time.Time
	graph, links      string
	isHead, localOnly bool
	isBranchTip       bool
}

type batchMsg struct {
	generation uint64
	entries    []logEntry
	done       bool
	err        error
}

func readHistoryBatch(ctx context.Context, reader history.Reader) batchMsg {
	if err := ctx.Err(); err != nil {
		return batchMsg{done: true, err: err}
	}
	page, err := reader.Next(ctx)
	batch := batchMsg{done: page.Done, err: err}
	for _, commit := range page.Commits {
		if err := ctx.Err(); err != nil {
			return batchMsg{done: true, err: err}
		}
		var refs []string
		for _, ref := range commit.Refs {
			refs = append(refs, cleanText(ref))
		}
		sort.Strings(refs)
		subject, _, _ := strings.Cut(commit.Message, "\n")
		batch.entries = append(batch.entries, logEntry{
			hash: commit.ID[:min(6, len(commit.ID))], fullHash: commit.ID,
			refs: refs, subject: cleanText(subject), message: cleanMessage(commit.Message), when: commit.When,
			graph: cleanText(commit.Graph), links: cleanText(commit.Links),
			isHead: commit.IsHead, localOnly: commit.LocalOnly, isBranchTip: commit.IsBranchTip,
		})
	}
	return batch
}
