package history

import (
	"context"
	"time"
)

// Reader walks one history snapshot. Cancellation ends the walk.
type Reader interface {
	Next(context.Context) (Page, error)
	// Close stops the walk without waiting for any in-flight reads.
	Close()
}

type Page struct {
	Commits []Commit
	Done    bool
}

type Commit struct {
	ID, Message                    string
	Refs                           []string
	When                           time.Time
	Graph, Links                   string
	IsHead, LocalOnly, IsBranchTip bool
}
