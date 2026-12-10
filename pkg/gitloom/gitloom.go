package gitloom

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/dector/git-loom/internal/gitbackend"
	"github.com/dector/git-loom/internal/remotebackend"
	"github.com/dector/git-loom/internal/tui"
	"github.com/dector/git-loom/pkg/vcp"
)

// CloseRequestedMsg is emitted when the user asks to close Gitloom. The host
// decides whether to remove the view or quit the program.
type CloseRequestedMsg = tui.CloseRequestedMsg

// New opens the configured repository and creates its Bubble Tea model.
// The caller owns the terminal and handles CloseRequestedMsg.
func New(source vcp.Source) (tea.Model, error) {
	return NewWithContext(context.Background(), source)
}

// NewWithContext is like New. Cancel ctx when the host removes the view
// without a CloseRequestedMsg to stop the view's outstanding reads.
func NewWithContext(ctx context.Context, source vcp.Source) (tea.Model, error) {
	switch source := source.(type) {
	case vcp.Git:
		switch backend := source.Backend.(type) {
		case vcp.Local:
			operations := vcp.GitOperations{}
			if !backend.ReadOnly {
				if backend.Operations == nil {
					operations = vcp.GitOperations{
						Stage: true, Commit: true, Stash: true,
						Push: true, Pull: true, AutoFetch: true,
					}
				} else {
					operations = *backend.Operations
				}
			}
			openRepo, err := gitbackend.LocalOpener(backend.Path, operations)
			if err != nil {
				return nil, err
			}
			model, err := tui.New(ctx, openRepo)
			if err != nil {
				return nil, err
			}
			return model, nil
		case vcp.Remote:
			openRepo, err := remotebackend.Opener(backend)
			if err != nil {
				return nil, err
			}
			model, err := tui.New(ctx, openRepo)
			if err != nil {
				return nil, err
			}
			return model, nil
		default:
			return nil, fmt.Errorf("unsupported Git backend: %T", backend)
		}
	default:
		return nil, fmt.Errorf("unsupported version control source: %T", source)
	}
}
