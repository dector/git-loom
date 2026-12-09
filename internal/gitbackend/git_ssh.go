package gitbackend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"
	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/proxy"
)

// networkSSHAuth is an operation-local marker for -F /dev/null. It is never
// passed to go-git's SSH transport, which always consults DefaultSSHConfig.
type networkSSHAuth struct{ method gitssh.AuthMethod }

func (*networkSSHAuth) Name() string   { return "ssh-without-config" }
func (*networkSSHAuth) String() string { return "ssh-without-config" }

type networkSSHTransport struct{ fallback transport.Transport }

func (t networkSSHTransport) NewUploadPackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.UploadPackSession, error) {
	if a, ok := auth.(*networkSSHAuth); ok {
		return newNetworkSSHSession(ep, a, false)
	}
	return t.fallback.NewUploadPackSession(ep, auth)
}
func (t networkSSHTransport) NewReceivePackSession(ep *transport.Endpoint, auth transport.AuthMethod) (transport.ReceivePackSession, error) {
	if a, ok := auth.(*networkSSHAuth); ok {
		return newNetworkSSHSession(ep, a, true)
	}
	return t.fallback.NewReceivePackSession(ep, auth)
}

// The native session uses public packp interfaces; go-git's reusable command
// transport lives in an internal package. No local git or ssh process is used.
type networkSSHSession struct {
	client    *ssh.Client
	session   *ssh.Session
	in        io.WriteCloser
	out       io.Reader
	receive   bool
	refs      *packp.AdvRefs
	closeOnce sync.Once
	closeErr  error
	stderr    chan string
}

func newNetworkSSHSession(ep *transport.Endpoint, auth *networkSSHAuth, receive bool) (_ *networkSSHSession, err error) {
	method := auth.method
	if method == nil {
		method, err = gitssh.DefaultAuthBuilder(ep.User)
		if err != nil {
			return nil, err
		}
	}
	cfg, err := method.ClientConfig()
	if err != nil {
		return nil, err
	}
	port := ep.Port
	if port <= 0 {
		port = 22
	}
	addr := net.JoinHostPort(ep.Host, strconv.Itoa(port))
	// Always use known_hosts for this path, including the actual endpoint's port.
	db, err := gitssh.NewKnownHostsDb()
	if err != nil {
		return nil, err
	}
	cfg.HostKeyCallback = db.HostKeyCallback()
	cfg.HostKeyAlgorithms = db.HostKeyAlgorithms(addr)
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()
	var conn net.Conn
	if ep.Proxy.URL != "" {
		u, e := ep.Proxy.FullURL()
		if e != nil {
			return nil, e
		}
		d, e := proxy.FromURL(u, proxy.Direct)
		if e != nil {
			return nil, e
		}
		cd, ok := d.(proxy.ContextDialer)
		if !ok {
			return nil, fmt.Errorf("SSH proxy does not support context dialing")
		}
		conn, err = cd.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = proxy.Dial(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = conn.Close()
		}
	}()
	// Bound the handshake too, not just the TCP connection.
	_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		return nil, err
	}
	s := &networkSSHSession{client: ssh.NewClient(c, chans, reqs), receive: receive, stderr: make(chan string, 1)}
	defer func() {
		if err != nil {
			_ = s.Close()
		}
	}()
	s.session, err = s.client.NewSession()
	if err != nil {
		return nil, err
	}
	s.in, err = s.session.StdinPipe()
	if err != nil {
		return nil, err
	}
	s.out, err = s.session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := s.session.StderrPipe()
	if err != nil {
		return nil, err
	}
	go func() {
		// Retain a bounded diagnostic, then drain the rest to prevent blocking.
		b, _ := io.ReadAll(io.LimitReader(stderr, 4096))
		_, _ = io.Copy(io.Discard, stderr)
		s.stderr <- strings.TrimSpace(string(b))
		close(s.stderr)
	}()
	command := transport.UploadPackServiceName
	if receive {
		command = transport.ReceivePackServiceName
	}
	err = s.session.Start(command + " " + networkSSHQuote(ep.Path))
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return s, nil
}

func networkSSHQuote(path string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == '\'' || c == '!' {
			b.WriteString("'\\")
			b.WriteByte(c)
			b.WriteByte('\'')
		} else {
			b.WriteByte(c)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// Cancel blocked SSH reads/writes by closing this operation's connection.
// Stop waits for the watcher so a completed request cannot be closed later.
func (s *networkSSHSession) watch(ctx context.Context) func() {
	stop, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-stop:
		}
	}()
	return func() { close(stop); <-exited }
}
func (s *networkSSHSession) Close() error {
	s.closeOnce.Do(func() {
		if s.session != nil {
			_ = s.session.Close()
		}
		s.closeErr = s.client.Close()
		if errors.Is(s.closeErr, net.ErrClosed) {
			s.closeErr = nil
		}
	})
	return s.closeErr
}
func (s *networkSSHSession) AdvertisedReferences() (*packp.AdvRefs, error) {
	return s.AdvertisedReferencesContext(context.Background())
}
func (s *networkSSHSession) AdvertisedReferencesContext(ctx context.Context) (_ *packp.AdvRefs, err error) {
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.refs != nil {
		return s.refs, nil
	}
	defer s.watch(ctx)()
	refs := packp.NewAdvRefs()
	err = refs.Decode(s.out)
	if err != nil && !(s.receive && errors.Is(err, packp.ErrEmptyAdvRefs)) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, packp.ErrEmptyAdvRefs) {
			return nil, transport.ErrEmptyRemoteRepository
		}
		if errors.Is(err, packp.ErrEmptyInput) {
			timer := time.NewTimer(10 * time.Second)
			defer timer.Stop()
			select {
			case <-timer.C:
				return nil, fmt.Errorf("SSH remote closed stdout without completing stderr")
			case diagnostic := <-s.stderr:
				if diagnostic != "" {
					return nil, fmt.Errorf("SSH remote: %s", diagnostic)
				}
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return nil, err
	}
	if !s.receive && refs.IsEmpty() {
		return nil, transport.ErrEmptyRemoteRepository
	}
	transport.FilterUnsupportedCapabilities(refs.Capabilities)
	s.refs = refs
	return refs, nil
}
func (s *networkSSHSession) UploadPack(ctx context.Context, req *packp.UploadPackRequest) (_ *packp.UploadPackResponse, err error) {
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if req.IsEmpty() {
		return nil, transport.ErrEmptyUploadPackRequest
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if _, err := s.AdvertisedReferencesContext(ctx); err != nil {
		return nil, err
	}
	stop := s.watch(ctx)
	success := false
	defer func() {
		if !success {
			stop()
			_ = s.Close()
		}
	}()
	if err := req.UploadRequest.Encode(s.in); err != nil {
		return nil, err
	}
	if err := req.UploadHaves.Encode(s.in, true); err != nil {
		return nil, err
	}
	if err := pktline.NewEncoder(s.in).Encodef("done\n"); err != nil {
		return nil, err
	}
	if err := s.in.Close(); err != nil {
		return nil, err
	}
	// UploadPackResponse keeps the stream alive until the caller closes it.
	stream := &networkSSHStream{Reader: s.out, session: s, stop: stop, ctx: ctx}
	response := packp.NewUploadPackResponse(req)
	if err := response.Decode(stream); err != nil {
		return nil, err
	}
	success = true
	return response, nil
}

type networkSSHStream struct {
	io.Reader
	ctx     context.Context
	session *networkSSHSession
	stop    func()
	once    sync.Once
	err     error
}

func (r *networkSSHStream) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if r.ctx.Err() != nil {
		err = r.ctx.Err()
	}
	return n, err
}
func (r *networkSSHStream) Close() error {
	r.once.Do(func() { r.stop(); r.err = r.session.Close() })
	return r.err
}
func (s *networkSSHSession) ReceivePack(ctx context.Context, req *packp.ReferenceUpdateRequest) (_ *packp.ReportStatus, err error) {
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if _, err := s.AdvertisedReferencesContext(ctx); err != nil {
		return nil, err
	}
	defer s.watch(ctx)()
	defer s.Close()
	if err := req.Encode(s.in); err != nil {
		return nil, err
	}
	if err := s.in.Close(); err != nil {
		return nil, err
	}
	var report *packp.ReportStatus
	if req.Capabilities.Supports(capability.ReportStatus) {
		out := s.out
		if req.Capabilities.Supports(capability.Sideband64k) || req.Capabilities.Supports(capability.Sideband) {
			size := sideband.Sideband
			if req.Capabilities.Supports(capability.Sideband64k) {
				size = sideband.Sideband64k
			}
			demux := sideband.NewDemuxer(size, out)
			demux.Progress = req.Progress
			out = demux
		}
		report = packp.NewReportStatus()
		if err := report.Decode(out); err != nil {
			return nil, err
		}
		if err := report.Error(); err != nil {
			return report, err
		}
	}
	return report, s.session.Wait()
}
