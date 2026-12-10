package spool_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/dector/git-loom/pkg/spool"
	"github.com/dector/git-loom/pkg/strand"
	"github.com/dector/git-loom/pkg/tug"
)

func TestTugSpoolRoundTrip(t *testing.T) {
	var canStage atomic.Bool
	canStage.Store(true)
	var stageCalls atomic.Int32
	host := httptest.NewServer(spool.Handler(func(_ context.Context, worktree string, method strand.Method) (spool.Operations, error) {
		if worktree != "project" {
			return spool.Operations{}, strand.RPCError{Code: strand.CodeNotFound, Message: "unknown worktree"}
		}
		if method == strand.MethodStage && !canStage.Load() {
			return spool.Operations{}, strand.RPCError{Code: strand.CodeForbidden, Message: "staging permission revoked"}
		}
		return spool.Operations{
			Capabilities: func(context.Context) (strand.CapabilitiesResult, error) {
				writes := []strand.Method{strand.MethodPush} // This worktree has no push callback.
				if canStage.Load() {
					writes = append(writes, strand.MethodStage)
				}
				return strand.CapabilitiesResult{Writes: writes}, nil
			},
			History: func(_ context.Context, params strand.HistoryParams) (strand.HistoryResult, error) {
				switch params.Cursor {
				case "":
					return strand.HistoryResult{Commits: []strand.HistoryCommit{{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}, NextCursor: "page-2"}, nil
				case "page-2":
					return strand.HistoryResult{Commits: []strand.HistoryCommit{{ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}}, nil
				default:
					return strand.HistoryResult{}, strand.RPCError{Code: strand.CodeConflict, Message: "unknown cursor"}
				}
			},
			Stage: func(_ context.Context, params strand.StageParams) (strand.StageResult, error) {
				stageCalls.Add(1)
				if !slices.Equal(params.Paths, []string{"docs/a b.md"}) {
					return strand.StageResult{}, strand.RPCError{Code: strand.CodeInvalidRequest, Message: "unexpected paths"}
				}
				return strand.StageResult{Staged: map[string]bool{"docs/a b.md": true}}, nil
			},
		}, nil
	}))
	t.Cleanup(host.Close)

	client, err := tug.NewClient(host.URL, "project", host.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	var first, second strand.HistoryResult
	if err := client.Call(ctx, strand.MethodHistoryList, strand.HistoryParams{}, &first); err != nil {
		t.Fatal(err)
	}
	if len(first.Commits) != 1 || first.NextCursor == "" {
		t.Fatalf("unexpected first history page: %+v", first)
	}
	if err := client.Call(ctx, strand.MethodHistoryList, strand.HistoryParams{Cursor: first.NextCursor}, &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Commits) != 1 || second.Commits[0].ID == first.Commits[0].ID || second.NextCursor != "" {
		t.Fatalf("unexpected second history page: %+v", second)
	}

	var capabilities strand.CapabilitiesResult
	if err := client.Call(ctx, strand.MethodCapabilities, nil, &capabilities); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(capabilities.Writes, []strand.Method{strand.MethodStage}) {
		t.Fatalf("unexpected capabilities: %v", capabilities.Writes)
	}

	params := strand.StageParams{Paths: []string{"docs/a b.md"}}
	var staged strand.StageResult
	if err := client.Call(ctx, strand.MethodStage, params, &staged); err != nil {
		t.Fatal(err)
	}
	if !staged.Staged["docs/a b.md"] || stageCalls.Load() != 1 {
		t.Fatalf("unexpected stage result: %+v, calls: %d", staged, stageCalls.Load())
	}

	canStage.Store(false) // The earlier capability response is now stale.
	var denied strand.StageResult
	err = client.Call(ctx, strand.MethodStage, params, &denied)
	rpcErr, ok := errors.AsType[*strand.RPCError](err)
	if !ok || rpcErr.Code != strand.CodeForbidden || denied.Staged != nil || stageCalls.Load() != 1 {
		t.Fatalf("expected a forbidden error without staging, got result %+v, error %v, calls %d", denied, err, stageCalls.Load())
	}
}

func TestTugSpoolCommitAndStash(t *testing.T) {
	const id = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const path = "docs/a b.md"
	const message = "Subject\n\nBody"
	var stashCalls atomic.Int32
	host := httptest.NewServer(spool.Handler(func(context.Context, string, strand.Method) (spool.Operations, error) {
		return spool.Operations{
			Capabilities: func(context.Context) (strand.CapabilitiesResult, error) {
				return strand.CapabilitiesResult{Writes: []strand.Method{strand.MethodCommit, strand.MethodStash}}, nil
			},
			CommitPreview: func(context.Context) (strand.CommitPreviewResult, error) {
				hooks := 1
				return strand.CommitPreviewResult{
					Files:     []strand.CommitFile{{Path: path, Unstaged: true, AutoStage: true}},
					HookCount: &hooks,
				}, nil
			},
			Commit: func(_ context.Context, params strand.CommitParams) (strand.CommitResult, error) {
				if params.Message != message || !params.AllTracked {
					return strand.CommitResult{}, strand.RPCError{Code: strand.CodeInvalidRequest, Message: "unexpected commit params"}
				}
				return strand.CommitResult{ID: id, Output: "hook ran"}, nil
			},
			Stash: func(_ context.Context, params strand.StashParams) (strand.OperationResult, error) {
				stashCalls.Add(1)
				if !slices.Equal(params.Paths, []string{path}) || params.Message != "WIP" {
					return strand.OperationResult{}, strand.RPCError{Code: strand.CodeInvalidRequest, Message: "unexpected stash params"}
				}
				return strand.OperationResult{Output: "stash output"}, strand.RPCError{Code: strand.CodeOperationFailed, Message: "stash failed"}
			},
		}, nil
	}))
	t.Cleanup(host.Close)

	client, err := tug.NewClient(host.URL, "project", host.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	var capabilities strand.CapabilitiesResult
	if err := client.Call(ctx, strand.MethodCapabilities, nil, &capabilities); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(capabilities.Writes, []strand.Method{strand.MethodCommit, strand.MethodStash}) {
		t.Fatalf("unexpected capabilities: %v", capabilities.Writes)
	}

	var preview strand.CommitPreviewResult
	if err := client.Call(ctx, strand.MethodCommitPreview, nil, &preview); err != nil {
		t.Fatal(err)
	}
	wantFiles := []strand.CommitFile{{Path: path, Unstaged: true, AutoStage: true}}
	if !slices.Equal(preview.Files, wantFiles) || preview.HookCount == nil || *preview.HookCount != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	var commit strand.CommitResult
	if err := client.Call(ctx, strand.MethodCommit, strand.CommitParams{Message: message, AllTracked: true}, &commit); err != nil {
		t.Fatal(err)
	}
	if commit.ID != id || commit.Output != "hook ran" {
		t.Fatalf("unexpected commit result: %+v", commit)
	}

	var stash strand.OperationResult
	err = client.Call(ctx, strand.MethodStash, strand.StashParams{Paths: []string{path}, Message: "WIP"}, &stash)
	if rpcErr, ok := errors.AsType[*strand.RPCError](err); !ok || rpcErr.Code != strand.CodeOperationFailed || stash.Output != "stash output" || stashCalls.Load() != 1 {
		t.Fatalf("expected partial stash result, got %+v and %v (calls: %d)", stash, err, stashCalls.Load())
	}

	err = client.Call(ctx, strand.MethodStash, strand.StashParams{}, nil)
	if rpcErr, ok := errors.AsType[*strand.RPCError](err); !ok || rpcErr.Code != strand.CodeInvalidRequest || stashCalls.Load() != 1 {
		t.Fatalf("expected empty stash selection to be rejected without a callback, got %v (calls: %d)", err, stashCalls.Load())
	}
}
