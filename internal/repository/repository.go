package repository

import (
	"context"
	"time"

	git "github.com/go-git/go-git/v5"

	"gitloom/internal/history"
	"gitloom/pkg/vcp"
)

// Opener opens a fresh repository snapshot for startup or refresh.
type Opener func() (Snapshot, error)

type Snapshot struct {
	Directory     string
	Revision      string
	History       history.Reader
	Files         vcp.FileReader
	LocalRepo     *git.Repository // Still used by local write commands.
	ReadUpstream  UpstreamCheck   // Optional. Uses cached refs only.
	FetchUpstream UpstreamCheck   // Optional. Fetches before reading status.
}

type UpstreamCheck func(context.Context) UpstreamResult

type UpstreamResult struct {
	Ahead, Behind int
	Operations    []Operation
}

type Operation struct {
	Started        time.Time
	Action, Output string
	Err            error
}
