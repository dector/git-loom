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
	StageFiles    Stager          // Optional.
	ReadUpstream  UpstreamCheck   // Optional. Uses cached refs only.
	FetchUpstream UpstreamCheck   // Optional. Fetches before reading status.
}

// Stager stages or unstages repository-relative paths. It returns the new
// staged flags for the worktree, even on a partial failure if available.
// A nil map means the flags could not be read; omitted paths are not staged.
type Stager func(paths []string, stage bool) (staged map[string]bool, err error)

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
