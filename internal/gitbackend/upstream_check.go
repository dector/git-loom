package gitbackend

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"

	"gitloom/internal/repository"
)

func checkUpstream(parent context.Context, directory string, fetch bool) repository.UpstreamResult {
	var result repository.UpstreamResult
	started := time.Now()
	repo, err := OpenNetworkRepository(directory)
	if err != nil {
		result.Operations = append(result.Operations, repository.Operation{Started: started, Action: "read Git config", Err: err})
		return result
	}
	cfg, err := repo.Config()
	if err != nil {
		result.Operations = append(result.Operations, repository.Operation{Started: started, Action: "read Git config", Err: err})
		return result
	}
	if fetch {
		remotes := make([]string, 0, len(cfg.Remotes))
		for name := range cfg.Remotes {
			remotes = append(remotes, name)
		}
		sort.Strings(remotes)
		// Fetch all remotes even for detached HEAD and continue after failures.
		for _, name := range remotes {
			ctx, cancel := context.WithTimeout(parent, 30*time.Second)
			started := time.Now()
			var output bytes.Buffer
			err := FetchRemote(ctx, repo, name, &output)
			if errors.Is(err, git.NoErrAlreadyUpToDate) {
				err = nil
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			cancel()
			result.Operations = append(result.Operations, repository.Operation{
				Started: started, Action: "git fetch --no-tags " + name,
				Output: strings.TrimSpace(output.String()), Err: err,
			})
		}
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	status, err := UpstreamStatus(ctx, repo, cfg)
	result.Ahead, result.Behind = status.Ahead, status.Behind
	if err != nil {
		result.Operations = append(result.Operations, repository.Operation{Started: time.Now(), Action: "count upstream commits", Err: err})
	}
	return result
}
