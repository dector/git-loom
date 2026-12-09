package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"

	"gitloom/internal/gitbackend"
)

// Serialize network operations so refresh and pull do not update refs together.
var networkMu sync.Mutex

type gitOperationMsg struct {
	started        time.Time
	action, output string
	err            error
}

func (m Model) runGitOperation(action string) tea.Cmd {
	directory := m.directory
	return func() tea.Msg {
		networkMu.Lock()
		defer networkMu.Unlock()
		started := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var output bytes.Buffer
		repo, err := gitbackend.OpenNetworkRepository(directory)
		if err == nil {
			switch action {
			case "push":
				err = pushCurrentBranch(ctx, repo, &output)
			case "pull":
				err = pullCurrentBranch(ctx, repo, &output)
			default:
				err = fmt.Errorf("unsupported Git operation: %s", action)
			}
		}
		if errors.Is(err, git.NoErrAlreadyUpToDate) {
			fmt.Fprintln(&output, "Already up to date.")
			err = nil
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return gitOperationMsg{started: started, action: action, output: strings.TrimSpace(output.String()), err: err}
	}
}

func currentBranch(repo *git.Repository) (*plumbing.Reference, *config.Config, error) {
	head, err := repo.Head()
	if err != nil {
		return nil, nil, err
	}
	if !head.Name().IsBranch() {
		return nil, nil, fmt.Errorf("detached HEAD: switch to a branch first")
	}
	cfg, err := repo.Config()
	return head, cfg, err
}

func pushCurrentBranch(ctx context.Context, repo *git.Repository, output *bytes.Buffer) error {
	head, cfg, err := currentBranch(repo)
	if err != nil {
		return err
	}
	branch := cfg.Branches[head.Name().Short()]
	remoteName := cfg.Raw.Section("branch").Subsection(head.Name().Short()).Option("pushRemote")
	if remoteName == "" {
		remoteName = cfg.Raw.Section("remote").Option("pushDefault")
	}
	if remoteName == "" && branch != nil {
		remoteName = branch.Remote
	}
	if remoteName == "" {
		remoteName = "origin"
	}
	mode := cfg.Raw.Section("push").Option("default")
	if mode == "" {
		mode = "simple"
	}
	target := head.Name()
	switch mode {
	case "simple", "upstream":
		if branch == nil || branch.Remote == "" || !branch.Merge.IsBranch() {
			return fmt.Errorf("branch %s has no upstream; configure one before pushing", head.Name().Short())
		}
		if mode == "upstream" && remoteName != branch.Remote {
			return fmt.Errorf("push.default=upstream requires pushing to the upstream remote")
		}
		if remoteName == branch.Remote {
			target = branch.Merge
			if mode == "simple" && target != head.Name() {
				return fmt.Errorf("upstream branch name differs; push.default=simple refuses this push")
			}
		}
	case "current":
	default:
		return fmt.Errorf("unsupported push.default=%s; only simple, upstream and current are supported", mode)
	}
	if remoteName == "." {
		return fmt.Errorf("pushing to the current repository is not supported")
	}
	remote, err := repo.Remote(remoteName)
	if err != nil {
		return err
	}
	remoteConfig := cfg.Raw.Section("remote").Subsection(remoteName)
	if len(remoteConfig.OptionAll("push")) != 0 {
		return fmt.Errorf("custom remote push refspecs are not supported; only the current branch can be pushed")
	}
	pushURLs := remoteConfig.OptionAll("pushurl")
	if len(pushURLs) > 1 || (len(pushURLs) == 0 && len(remoteConfig.OptionAll("url")) > 1) {
		return fmt.Errorf("multiple push destinations are unsupported; configure a single push URL")
	}
	urls := remote.Config().URLs
	if len(urls) == 0 {
		return fmt.Errorf("remote %s has no URL", remoteName)
	}
	url, err := gitbackend.NetworkRemoteURL(repo, urls[len(urls)-1])
	if err != nil {
		return err
	}
	auth, err := gitbackend.NetworkAuth(repo, url)
	if err != nil {
		return err
	}
	// Never use configured push refspecs: they may force, delete, or push other branches.
	err = remote.PushContext(ctx, &git.PushOptions{
		RemoteName: remoteName, RemoteURL: url, Auth: auth, Progress: output,
		RefSpecs: []config.RefSpec{config.RefSpec(head.Name().String() + ":" + target.String())},
		Force:    false,
	})
	if err == nil {
		fmt.Fprintf(output, "Pushed %s to %s/%s.\n", head.Name().Short(), remoteName, target.Short())
	}
	return err
}

func pullCurrentBranch(ctx context.Context, repo *git.Repository, output *bytes.Buffer) error {
	head, cfg, err := currentBranch(repo)
	if err != nil {
		return err
	}
	branch := cfg.Branches[head.Name().Short()]
	if branch == nil || branch.Remote == "" || !branch.Merge.IsBranch() {
		return fmt.Errorf("branch %s has no upstream; configure one before pulling", head.Name().Short())
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return err
	}
	status, err := worktree.Status()
	if err != nil {
		return err
	}
	if !status.IsClean() {
		return fmt.Errorf("pull requires a clean working tree; commit or stash your changes first")
	}
	if branch.Remote != "." {
		if err := gitbackend.FetchRemote(ctx, repo, branch.Remote, output); err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
			return err
		}
	}
	target, err := gitbackend.UpstreamReference(repo, cfg, branch)
	if err != nil {
		return err
	}
	if head.Hash() == target.Hash() {
		return git.NoErrAlreadyUpToDate
	}
	local, err := repo.CommitObject(head.Hash())
	if err != nil {
		return err
	}
	upstream, err := repo.CommitObject(target.Hash())
	if err != nil {
		return err
	}
	ff, err := local.IsAncestor(upstream)
	if err != nil {
		return err
	}
	if !ff {
		ahead, err := upstream.IsAncestor(local)
		if err != nil {
			return err
		}
		if ahead {
			return git.NoErrAlreadyUpToDate
		}
		return fmt.Errorf("branches have diverged: only fast-forward pulls are allowed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Reset checks for unstaged changes before moving HEAD. Never create a merge.
	if err := worktree.Reset(&git.ResetOptions{Commit: target.Hash(), Mode: git.MergeReset}); err != nil {
		return err
	}
	fmt.Fprintf(output, "Fast-forwarded %s to %s.\n", head.Name().Short(), target.Hash().String()[:7])
	return nil
}
