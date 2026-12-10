// Package tug provides an HTTP client for the Strand RPC protocol.
package tug

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/dector/git-loom/pkg/strand"
)

const (
	callTimeout     = 2 * time.Minute
	maxResponseSize = 32 << 20 // 32 MiB
)

// Client sends requests to one Strand endpoint and worktree. It can be used
// concurrently. It does not cache capabilities or retry writes.
type Client struct {
	endpoint string
	worktree string
	http     http.Client
}

// NewClient validates the endpoint without making any network calls. Pass an
// HTTP client to use its transport, credentials, or shorter timeout. Redirects
// are not followed: endpoint must be the final RPC URL.
func NewClient(endpoint, worktree string, client *http.Client) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, fmt.Errorf("Strand endpoint must be an absolute HTTP(S) URL without user info or a fragment")
	}
	if worktree == "" {
		return nil, fmt.Errorf("Strand worktree ID is empty")
	}
	if client == nil {
		client = http.DefaultClient
	}
	c := &Client{endpoint: u.String(), worktree: worktree, http: *client}
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c, nil
}

// Call POSTs one Strand request and decodes the method-specific result. If the
// host returned both a result and an RPC error, Call decodes the partial result
// before returning the *strand.RPCError. Use nil params for parameterless methods.
func (c *Client) Call(ctx context.Context, method strand.Method, params, result any) error {
	request := strand.Request{Version: strand.Version, Worktree: c.worktree, Method: method}
	if params != nil {
		var err error
		request.Params, err = json.Marshal(params)
		if err != nil {
			return fmt.Errorf("encode Strand %s params: %w", method, err)
		}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("encode Strand request: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create Strand request: %w", err)
	}
	req.GetBody = nil // Do not make the POST replayable.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("call Strand %s: %w", method, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return fmt.Errorf("read Strand %s response: %w", method, err)
	}
	if len(data) > maxResponseSize {
		return fmt.Errorf("Strand %s response exceeds %d bytes", method, maxResponseSize)
	}

	var reply strand.Response
	statusOK := resp.StatusCode >= 200 && resp.StatusCode < 300
	if err := json.Unmarshal(data, &reply); err != nil {
		if !statusOK {
			return fmt.Errorf("Strand %s: HTTP %d", method, resp.StatusCode)
		}
		return fmt.Errorf("decode Strand %s response: %w", method, err)
	}
	if !statusOK && reply.Error == nil {
		return fmt.Errorf("Strand %s: HTTP %d", method, resp.StatusCode)
	}
	if reply.Version != strand.Version {
		return fmt.Errorf("Strand %s response version %d, expected %d", method, reply.Version, strand.Version)
	}
	if len(reply.Result) > 0 && !bytes.Equal(reply.Result, []byte("null")) {
		if result != nil {
			if err := json.Unmarshal(reply.Result, result); err != nil {
				return fmt.Errorf("decode Strand %s result: %w", method, err)
			}
		}
	} else if reply.Error == nil {
		return fmt.Errorf("Strand %s response has no result", method)
	}
	if reply.Error != nil {
		return reply.Error
	}
	return nil
}
