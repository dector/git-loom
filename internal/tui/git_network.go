package tui

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

func init() {
	// The default file transport runs git-upload-pack/git-receive-pack binaries.
	client.InstallProtocol("file", localRepositoryTransport{})
	// Route only explicitly marked operations around go-git's SSH config
	// reader. Unmarked operations retain the normal SSH transport.
	client.InstallProtocol("ssh", networkSSHTransport{fallback: client.Protocols["ssh"]})
}

type localRepositoryTransport struct{}

func (localRepositoryTransport) NewUploadPackSession(endpoint *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	store, err := (localRepositoryLoader{}).Load(endpoint)
	if err != nil {
		return nil, err
	}
	session, err := server.NewClient(server.MapLoader{endpoint.String(): store}).NewUploadPackSession(endpoint, auth)
	if err != nil {
		return nil, err
	}
	return &localUploadSession{UploadPackSession: session, store: store}, nil
}

func (localRepositoryTransport) NewReceivePackSession(_ *transport.Endpoint, _ transport.AuthMethod) (transport.ReceivePackSession, error) {
	// The embedded server does not compare the advertised old ref atomically.
	// Even Force=false could overwrite a concurrent push. Fail closed instead.
	return nil, fmt.Errorf("local filesystem pushes are unsupported: use an SSH or HTTPS remote for safe concurrent updates")
}

type localUploadSession struct {
	transport.UploadPackSession
	store storer.Storer
}

func (s *localUploadSession) UploadPack(ctx context.Context, request *packp.UploadPackRequest) (*packp.UploadPackResponse, error) {
	// The embedded server cannot walk unknown haves, unlike a real Git server.
	// A diverged client's local-only commits must not be sent to that walker.
	filtered := *request
	filtered.Haves = nil
	for _, hash := range request.Haves {
		if err := s.store.HasEncodedObject(hash); err == nil {
			filtered.Haves = append(filtered.Haves, hash)
		} else if err != plumbing.ErrObjectNotFound {
			return nil, err
		}
	}
	return s.UploadPackSession.UploadPack(ctx, &filtered)
}

type localRepositoryLoader struct{}

func (localRepositoryLoader) Load(endpoint *transport.Endpoint) (storer.Storer, error) {
	if endpoint.Host != "" && endpoint.Host != "localhost" {
		return nil, fmt.Errorf("unsupported file remote host: %s", endpoint.Host)
	}
	repo, err := git.PlainOpen(endpoint.Path)
	if err != nil {
		return nil, err
	}
	return repo.Storer, nil
}

// Resolve relative local remotes against the worktree, not the TUI's process cwd.
func networkRemoteURL(repo *git.Repository, raw string) (string, error) {
	endpoint, err := transport.NewEndpoint(raw)
	if err != nil {
		return "", err
	}
	if endpoint.Protocol != "file" || filepath.IsAbs(endpoint.Path) {
		return raw, nil
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	return filepath.Join(worktree.Filesystem.Root(), endpoint.Path), nil
}

func fetchRemote(ctx context.Context, repo *git.Repository, name string, output *bytes.Buffer) error {
	remote, err := repo.Remote(name)
	if err != nil {
		return err
	}
	if len(remote.Config().URLs) == 0 {
		return fmt.Errorf("remote %s has no URL", name)
	}
	url, err := networkRemoteURL(repo, remote.Config().URLs[0])
	if err != nil {
		return err
	}
	auth, err := networkAuth(repo, url)
	if err != nil {
		return err
	}
	return remote.FetchContext(ctx, &git.FetchOptions{
		RemoteName: name, RemoteURL: url, Auth: auth, Progress: output, Tags: git.NoTags,
	})
}

func upstreamReference(repo *git.Repository, cfg *config.Config, branch *config.Branch) (*plumbing.Reference, error) {
	if branch.Remote == "." {
		return repo.Reference(branch.Merge, true)
	}
	remote := cfg.Remotes[branch.Remote]
	if remote == nil {
		return nil, fmt.Errorf("upstream remote %s is not configured", branch.Remote)
	}
	for _, spec := range remote.Fetch {
		if err := spec.Validate(); err != nil {
			return nil, err
		}
		if spec.Match(branch.Merge) {
			return repo.Reference(spec.Dst(branch.Merge), true)
		}
	}
	return nil, fmt.Errorf("no fetch refspec maps upstream %s", branch.Merge)
}

func aheadBehind(ctx context.Context, repo *git.Repository, local, upstream plumbing.Hash) (ahead, behind int, err error) {
	if local == upstream {
		return 0, 0, nil
	}
	shallow, err := repo.Storer.Shallow()
	if err != nil {
		return 0, 0, err
	}
	boundaries := make(map[plumbing.Hash]bool, len(shallow))
	for _, hash := range shallow {
		boundaries[hash] = true
	}
	reachable := func(tip plumbing.Hash) (map[plumbing.Hash]bool, error) {
		seen := make(map[plumbing.Hash]bool)
		queue := []plumbing.Hash{tip}
		for len(queue) > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			hash := queue[len(queue)-1]
			queue = queue[:len(queue)-1]
			if seen[hash] {
				continue
			}
			seen[hash] = true
			if boundaries[hash] {
				continue
			}
			commit, err := repo.CommitObject(hash)
			if err != nil {
				return nil, err
			}
			queue = append(queue, commit.ParentHashes...)
		}
		return seen, nil
	}
	left, err := reachable(local)
	if err != nil {
		return 0, 0, err
	}
	right, err := reachable(upstream)
	if err != nil {
		return 0, 0, err
	}
	for hash := range left {
		if !right[hash] {
			ahead++
		}
	}
	for hash := range right {
		if !left[hash] {
			behind++
		}
	}
	return ahead, behind, nil
}
