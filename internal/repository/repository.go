package repository

import (
	git "github.com/go-git/go-git/v5"

	"gitloom/internal/history"
	"gitloom/pkg/vcp"
)

// Opener opens a fresh repository snapshot for startup or refresh.
type Opener func() (Snapshot, error)

type Snapshot struct {
	Directory string
	Revision  string
	History   history.Reader
	Files     vcp.FileReader
	LocalRepo *git.Repository // Still used by local write commands.
}
