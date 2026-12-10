package remotebackend

import (
	"context"
	"encoding/hex"
	"errors"
	"sync"

	"github.com/dector/git-loom/internal/history"
	"github.com/dector/git-loom/pkg/strand"
	"github.com/dector/git-loom/pkg/tug"
)

type historyReader struct {
	client *tug.Client
	closed context.Context
	close  context.CancelFunc

	mu     sync.Mutex
	cursor string
	done   bool
}

func newHistory(client *tug.Client) *historyReader {
	ctx, cancel := context.WithCancel(context.Background())
	return &historyReader{client: client, closed: ctx, close: cancel}
}

func (h *historyReader) Close() { h.close() }

func (h *historyReader) Next(ctx context.Context) (history.Page, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.done || h.closed.Err() != nil {
		return history.Page{Done: true}, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(h.closed, cancel)
	defer stop()

	var result strand.HistoryResult
	err := h.client.Call(ctx, strand.MethodHistoryList, strand.HistoryParams{Cursor: h.cursor}, &result)
	if ctx.Err() != nil {
		h.done = true
		return history.Page{Done: true}, ctx.Err()
	}
	if h.closed.Err() != nil {
		return history.Page{Done: true}, nil
	}
	if err != nil {
		h.done = true
		return history.Page{Done: true}, err
	}
	page := history.Page{Done: result.NextCursor == "", Commits: make([]history.Commit, 0, len(result.Commits))}
	for _, c := range result.Commits {
		if !validCommitID(c.ID) {
			h.done = true
			return history.Page{Done: true}, errors.New("Strand history contains an invalid commit ID")
		}
		page.Commits = append(page.Commits, history.Commit{
			ID: c.ID, Message: c.Message, When: c.When, Refs: c.Refs,
			Graph: c.Graph, Links: c.Links, IsHead: c.IsHead,
			LocalOnly: c.LocalOnly, IsBranchTip: c.IsBranchTip,
		})
	}
	h.cursor, h.done = result.NextCursor, page.Done
	return page, nil
}

func validCommitID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	var bytes [32]byte
	_, err := hex.Decode(bytes[:], []byte(id))
	return err == nil
}
