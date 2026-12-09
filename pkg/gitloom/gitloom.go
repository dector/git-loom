package gitloom

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"gitloom/internal/gitbackend"
	"gitloom/internal/tui"
	"gitloom/pkg/vcp"
)

// CloseRequestedMsg is emitted when the user asks to close Gitloom. The host
// decides whether to remove the view or quit the program.
type CloseRequestedMsg = tui.CloseRequestedMsg

// New opens the configured repository and creates its Bubble Tea model.
// The caller owns the terminal and handles CloseRequestedMsg.
func New(source vcp.Source) (tea.Model, error) {
	switch source := source.(type) {
	case vcp.Git:
		switch backend := source.Backend.(type) {
		case vcp.Local:
			openRepo, err := gitbackend.LocalOpener(backend.Path)
			if err != nil {
				return nil, err
			}
			model, err := tui.New(openRepo)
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
