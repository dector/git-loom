package repository

import (
	"context"
	"time"

	"github.com/dector/git-loom/internal/history"
	"github.com/dector/git-loom/pkg/vcp"
)

// Opener opens a fresh repository snapshot for startup or refresh.
type Opener func(context.Context) (Snapshot, error)

type Snapshot struct {
	Directory     string
	Revision      string
	History       history.Reader
	Files         vcp.FileReader
	PushBranch    BranchSync    // Optional.
	PullBranch    BranchSync    // Optional.
	StashFiles    Stasher       // Optional.
	Committer     Committer     // Optional.
	StageFiles    Stager        // Optional.
	ReadUpstream  UpstreamCheck // Optional. Uses cached refs only.
	FetchUpstream UpstreamCheck // Optional. Fetches before reading status.
}

// BranchSync pushes or pulls the current branch. Output can be available even
// when the operation fails.
type BranchSync func(context.Context) (output string, err error)

// Stasher stashes selected files, including untracked files. Paths are literal,
// worktree-relative filenames. Output can be available even when err is set.
type Stasher func(ctx context.Context, paths []string, message string) (output string, err error)

// Stager stages or unstages repository-relative paths. It returns the new
// staged flags for the worktree, even on a partial failure if available.
// A nil map means the flags could not be read; omitted paths are not staged.
type Stager func(paths []string, stage bool) (staged map[string]bool, err error)

// Committer provides commit status, creation, and draft storage.
type Committer interface {
	Files(context.Context) ([]CommitFile, error)
	HookCount() (int, error)
	Commit(ctx context.Context, text string, all bool) (hash, output string, err error)
	ReadDraft() (string, error)
	SaveDraft(text string) error // An empty draft is removed.
}

type CommitFile struct {
	Path             string
	Staged, Unstaged bool
	AutoStage        bool // Included when committing all tracked changes.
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
