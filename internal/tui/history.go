package tui

import (
	"context"
	"sort"
	"strings"
	"time"

	"gitloom/internal/history"
)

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
	page, err := reader.Next(ctx)
	batch := batchMsg{done: page.Done, err: err}
	for _, commit := range page.Commits {
		var refs []string
		for _, ref := range commit.Refs {
			refs = append(refs, cleanText(ref))
		}
		sort.Strings(refs)
		subject, _, _ := strings.Cut(commit.Message, "\n")
		batch.entries = append(batch.entries, logEntry{
			hash: commit.ID[:min(6, len(commit.ID))], fullHash: commit.ID,
			refs: refs, subject: cleanText(subject), message: cleanMessage(commit.Message), when: commit.When,
			graph: commit.Graph, links: commit.Links,
			isHead: commit.IsHead, localOnly: commit.LocalOnly, isBranchTip: commit.IsBranchTip,
		})
	}
	return batch
}
