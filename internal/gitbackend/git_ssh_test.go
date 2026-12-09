package gitbackend

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-git/go-billy/v5/memfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/go-git/go-git/v5/storage/memory"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

func networkTestKey(t *testing.T) (ed25519.PrivateKey, ssh.Signer, string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "test")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "identity")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	return key, signer, path
}
func networkTestRepo(t *testing.T, command string) *git.Repository {
	t.Helper()
	t.Setenv("GIT_SSH_COMMAND", command)
	t.Setenv("GIT_SSH_VARIANT", "ssh")
	repo, err := git.Init(memory.NewStorage(), memfs.New())
	if err != nil {
		t.Fatal(err)
	}
	return repo
}
func TestNetworkSSHConfigArguments(t *testing.T) {
	_, _, key := networkTestKey(t)
	for _, tc := range []struct {
		command, errorPart string
		marked             bool
	}{
		{"ssh -F /dev/null -i " + key, "", true},
		{"ssh -F/dev/null -i " + key + " -o IdentitiesOnly=yes", "", true},
		{"ssh -F/dev/null", "", true},
		{"ssh -F", "requires a config path", false},
		{"ssh -F /tmp/config", "only -F /dev/null", false},
		{"ssh -F/tmp/config", "only -F /dev/null", false},
		{"ssh -F/dev/null -o IdentitiesOnly=yes", "requires an explicit -i", false},
		{"ssh -i " + key, "", false},
		{"ssh", "", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			repo := networkTestRepo(t, tc.command)
			auth, err := networkAuth(repo, "ssh://git@127.0.0.1/repo")
			if tc.errorPart != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorPart) {
					t.Fatalf("got %v, want %s", err, tc.errorPart)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			_, marked := auth.(*networkSSHAuth)
			if marked != tc.marked {
				t.Fatalf("marked=%v", marked)
			}
			if a, ok := auth.(*networkSSHAuth); ok && strings.Contains(tc.command, "-i ") {
				if _, ok := a.method.(*gitssh.PublicKeys); !ok {
					t.Fatalf("explicit identity is not exclusive: %T", a.method)
				}
			}
		})
	}
}

type networkFallback struct{ calls []transport.AuthMethod }

var errNetworkDelegated = errors.New("delegated")

func (f *networkFallback) NewUploadPackSession(_ *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	f.calls = append(f.calls, auth)
	return nil, errNetworkDelegated
}
func (f *networkFallback) NewReceivePackSession(_ *transport.Endpoint, auth transport.AuthMethod) (transport.ReceivePackSession, error) {
	f.calls = append(f.calls, auth)
	return nil, errNetworkDelegated
}
func TestNetworkSSHCoreCommand(t *testing.T) {
	repo := networkTestRepo(t, "")
	if err := os.Unsetenv("GIT_SSH_COMMAND"); err != nil {
		t.Fatal(err)
	}
	cfg, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Raw.Section("core").SetOption("sshCommand", "ssh -F/dev/null")
	if err := repo.SetConfig(cfg); err != nil {
		t.Fatal(err)
	}
	auth, err := networkAuth(repo, "ssh://git@example.com/repo")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := auth.(*networkSSHAuth); !ok {
		t.Fatalf("core.sshCommand did not mark auth: %T", auth)
	}
}

func TestNetworkSSHQuote(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"a b", "'a b'"},
		{"a'b!c", "'a'\\''b'\\!'c'"},
		{"a\xffb", "'a\xffb'"},
	} {
		if got := networkSSHQuote(tc.path); got != tc.want {
			t.Fatalf("quote %q: got %q want %q", tc.path, got, tc.want)
		}
	}
}

func TestNetworkSSHDelegatesUnmarked(t *testing.T) {
	f := &networkFallback{}
	tr := networkSSHTransport{fallback: f}
	_, signer, _ := networkTestKey(t)
	for _, auth := range []transport.AuthMethod{nil, &gitssh.PublicKeys{User: "git", Signer: signer}} {
		if _, err := tr.NewUploadPackSession(nil, auth); err != errNetworkDelegated {
			t.Fatal(err)
		}
		if _, err := tr.NewReceivePackSession(nil, auth); err != errNetworkDelegated {
			t.Fatal(err)
		}
		if f.calls[len(f.calls)-1] != auth {
			t.Fatal("auth changed")
		}
	}
}

// SSH fixture runs the public go-git server codecs over an in-process SSH
// server, never a system git/ssh binary or a user's repository.
func networkTestSSHServer(t *testing.T, host, identity ssh.Signer) (string, *git.Repository) {
	t.Helper()
	repo, err := git.Init(memory.NewStorage(), memfs.New())
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if string(key.Marshal()) != string(identity.PublicKey().Marshal()) {
			return nil, errors.New("wrong identity")
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	ep, _ := transport.NewEndpoint("ssh://git@" + listener.Addr().String() + "/repo")
	backend := server.NewServer(server.MapLoader{ep.String(): repo.Storer})
	var wg sync.WaitGroup
	accepted := make(chan struct{})
	t.Cleanup(func() { _ = listener.Close(); <-accepted; wg.Wait() })
	go func() {
		defer close(accepted)
		for {
			raw, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer raw.Close()
				conn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
				if err != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(reqs)
				for incoming := range chans {
					channel, requests, err := incoming.Accept()
					if err != nil {
						return
					}
					func() {
						defer channel.Close()
						request := <-requests
						if request == nil {
							return
						}
						var exec struct{ Command string }
						if request.Type != "exec" || ssh.Unmarshal(request.Payload, &exec) != nil {
							return
						}
						_ = request.Reply(true, nil)
						var serveErr error
						if strings.HasPrefix(exec.Command, "git-upload-pack ") {
							session, e := backend.NewUploadPackSession(ep, nil)
							if e != nil {
								return
							}
							defer session.Close()
							refs, e := session.AdvertisedReferences()
							if e != nil {
								return
							}
							if e = refs.Encode(channel); e != nil {
								return
							}
							req := packp.NewUploadPackRequest()
							if e = req.Decode(channel); e != nil {
								return
							}
							response, e := session.UploadPack(context.Background(), req)
							if e == nil {
								serveErr = response.Encode(channel)
								_ = response.Close()
							} else {
								serveErr = e
							}
						} else {
							session, e := backend.NewReceivePackSession(ep, nil)
							if e != nil {
								return
							}
							defer session.Close()
							refs, e := session.AdvertisedReferences()
							if e != nil {
								return
							}
							if e = refs.Encode(channel); e != nil {
								return
							}
							req := packp.NewReferenceUpdateRequest()
							if e = req.Decode(struct{ io.Reader }{channel}); e != nil {
								return
							}
							report, e := session.ReceivePack(context.Background(), req)
							if e != nil {
								serveErr = e
							} else if report != nil {
								serveErr = report.Encode(channel)
							}
						}
						status := uint32(0)
						if serveErr != nil {
							status = 1
						}
						_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
					}()
				}
			}()
		}
	}()
	return ep.String(), repo
}

func TestNetworkSSHNativeFetchPush(t *testing.T) {
	key, identity, path := networkTestKey(t)
	_, host, _ := networkTestKey(t)
	url, remote := networkTestSSHServer(t, host, identity)
	ep, _ := transport.NewEndpoint(url)
	known := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(known, []byte(knownhosts.Line([]string{net.JoinHostPort(ep.Host, fmt.Sprint(ep.Port))}, host.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSH_KNOWN_HOSTS", known)
	// A real conflicting user config must not affect the native path.
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("Host *\n HostName invalid.example\n Port 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	originalConfig := gitssh.DefaultSSHConfig
	repo := networkTestRepo(t, "ssh -F/dev/null -i "+path+" -o IdentitiesOnly=yes")
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{url}}); err != nil {
		t.Fatal(err)
	}
	wt, _ := repo.Worktree()
	f, _ := wt.Filesystem.Create("file")
	_, _ = io.WriteString(f, "native SSH\n")
	_ = f.Close()
	_, _ = wt.Add("file")
	hash, err := wt.Commit("initial", &git.CommitOptions{Author: &object.Signature{Name: "test", Email: "test@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := networkAuth(repo, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.PushContext(context.Background(), &git.PushOptions{RemoteName: "origin", Auth: auth}); err != nil {
		t.Fatal(err)
	}
	ref, err := remote.Reference(plumbing.NewBranchReferenceName("master"), true)
	if err != nil || ref.Hash() != hash {
		t.Fatalf("push ref %v: %v", ref, err)
	}
	// No -i: use an in-process agent through the real default auth builder.
	sock, err := net.Listen("unix", filepath.Join(t.TempDir(), "agent"))
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	ring := agent.NewKeyring()
	if err := ring.Add(agent.AddedKey{PrivateKey: key}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, e := sock.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); _ = agent.ServeAgent(ring, c) }()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock.Addr().String())
	fetched := networkTestRepo(t, "ssh -F /dev/null")
	if _, err := fetched.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{url}}); err != nil {
		t.Fatal(err)
	}
	auth, err = networkAuth(fetched, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := fetched.FetchContext(context.Background(), &git.FetchOptions{RemoteName: "origin", Auth: auth}); err != nil {
		t.Fatal(err)
	}
	got, err := fetched.Reference(plumbing.NewRemoteReferenceName("origin", "master"), true)
	if err != nil || got.Hash() != hash {
		t.Fatalf("fetch ref %v: %v", got, err)
	}
	if gitssh.DefaultSSHConfig != originalConfig {
		t.Fatal("global SSH config changed")
	}
	// A streaming fetch watcher remains active after the request phase and
	// returns context cancellation, rather than a socket-close error.
	session, err := newNetworkSSHSession(ep, auth.(*networkSSHAuth), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.AdvertisedReferences(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stream := &networkSSHStream{Reader: session.out, session: session, ctx: ctx, stop: session.watch(ctx)}
	cancel()
	if _, err := stream.Read(make([]byte, 1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("stream cancellation: %v", err)
	}
	_ = stream.Close()
	// Unknown server keys remain rejected even under -F /dev/null.
	if err := os.WriteFile(known, nil, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = networkSSHTransport{}.NewUploadPackSession(ep, auth)
	if err == nil || !strings.Contains(err.Error(), "knownhosts") {
		t.Fatalf("expected known_hosts rejection, got %v", err)
	}
}
