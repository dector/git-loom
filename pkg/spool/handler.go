// Package spool adapts an application's Git operations to a Strand HTTP endpoint.
package spool

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dector/git-loom/pkg/strand"
)

const maxRequestSize = 1 << 20 // 1 MiB

// ResolveFunc resolves an opaque worktree ID and authorizes the requested method
// for the caller on every request. Use the context from the app's authentication
// middleware. Do not treat worktree as a filesystem path. Return a Strand RPC
// error to expose an intentional failure to the client.
type ResolveFunc func(ctx context.Context, worktree string, method strand.Method) (Operations, error)

// Operations binds the app's handlers to a resolved worktree. The app owns
// coordination of writes to the underlying worktree, including writes outside
// Spool. File paths are literal, not Git pathspecs. The app must preserve that
// distinction and enforce its platform's path rules when invoking Git.
//
// A nil Capabilities function advertises no writes. When present it must report
// caller-specific permissions, and Spool filters out unimplemented operations.
// Nil operation functions are unavailable to the caller. To advertise commit,
// provide both CommitPreview and Commit. UpstreamStatus uses cached refs only.
// Output returned by write handlers must be safe to expose to the caller.
type Operations struct {
	Capabilities   func(context.Context) (strand.CapabilitiesResult, error)
	RepositoryInfo func(context.Context) (strand.RepositoryInfoResult, error)
	History        func(context.Context, strand.HistoryParams) (strand.HistoryResult, error)
	Changes        func(context.Context, strand.ChangesParams) (strand.ChangesResult, error)
	Diff           func(context.Context, strand.DiffParams) (strand.DiffResult, error)
	CommitPreview  func(context.Context) (strand.CommitPreviewResult, error)
	UpstreamStatus func(context.Context) (strand.UpstreamResult, error)
	Stage          func(context.Context, strand.StageParams) (strand.StageResult, error)
	Unstage        func(context.Context, strand.StageParams) (strand.StageResult, error)
	Commit         func(context.Context, strand.CommitParams) (strand.CommitResult, error)
	Stash          func(context.Context, strand.StashParams) (strand.OperationResult, error)
}

// Handler serves Strand JSON requests over HTTP POST. Mount it at the final RPC
// URL behind the embedding application's authentication middleware.
func Handler(resolve ResolveFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			reply(w, http.StatusMethodNotAllowed, nil, rpcError(strand.CodeInvalidRequest, "use POST"))
			return
		}
		contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || contentType != "application/json" {
			reply(w, http.StatusUnsupportedMediaType, nil, rpcError(strand.CodeInvalidRequest, "use application/json"))
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestSize))
		if err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				reply(w, http.StatusRequestEntityTooLarge, nil, rpcError(strand.CodeInvalidRequest, "request is too large"))
			} else {
				reply(w, http.StatusBadRequest, nil, rpcError(strand.CodeInvalidRequest, "cannot read request"))
			}
			return
		}
		var request strand.Request
		if !utf8.Valid(body) || !decodeObject(body, &request) || request.Worktree == "" || request.Method == "" {
			reply(w, http.StatusBadRequest, nil, rpcError(strand.CodeInvalidRequest, "expected a Strand request with worktree and method"))
			return
		}
		if request.Version != strand.Version {
			reply(w, http.StatusBadRequest, nil, rpcError(strand.CodeUnsupportedVersion, "unsupported Strand version"))
			return
		}
		result, callErr := dispatch(r.Context(), resolve, request)
		wireErr := publicError(callErr)
		reply(w, statusFor(wireErr), result, wireErr)
	})
}

func dispatch(ctx context.Context, resolve ResolveFunc, request strand.Request) (any, error) {
	var history strand.HistoryParams
	var changes strand.ChangesParams
	var diff strand.DiffParams
	var stage strand.StageParams
	var commit strand.CommitParams
	var stash strand.StashParams
	switch request.Method {
	case strand.MethodCapabilities, strand.MethodRepositoryInfo, strand.MethodUpstreamStatus, strand.MethodCommitPreview:
		var params map[string]json.RawMessage
		if len(request.Params) != 0 && (!decodeObject(request.Params, &params) || len(params) != 0) {
			return nil, rpcError(strand.CodeInvalidRequest, "method takes no parameters")
		}
	case strand.MethodHistoryList:
		if !decodeObject(request.Params, &history) {
			return nil, rpcError(strand.CodeInvalidRequest, "expected history parameters")
		}
	case strand.MethodChangesList:
		if !decodeObject(request.Params, &changes) || !validRevision(changes.Revision) {
			return nil, rpcError(strand.CodeInvalidRequest, "expected an empty revision or a full commit ID")
		}
	case strand.MethodDiffGet:
		if !decodeObject(request.Params, &diff) || !validRevision(diff.Revision) || !validPath(diff.Path) {
			return nil, rpcError(strand.CodeInvalidRequest, "expected a literal worktree-relative path and an empty revision or full commit ID")
		}
	case strand.MethodStage, strand.MethodUnstage:
		if !decodeObject(request.Params, &stage) || !validPaths(stage.Paths) {
			return nil, rpcError(strand.CodeInvalidRequest, "operation requires literal worktree-relative paths")
		}
	case strand.MethodCommit:
		if !decodeObject(request.Params, &commit) || strings.TrimSpace(commit.Message) == "" {
			return nil, rpcError(strand.CodeInvalidRequest, "commit requires a message")
		}
	case strand.MethodStash:
		if !decodeObject(request.Params, &stash) || !validPaths(stash.Paths) {
			return nil, rpcError(strand.CodeInvalidRequest, "stash requires literal worktree-relative paths")
		}
	default:
		return nil, rpcError(strand.CodeUnknownMethod, "method is not implemented by Spool")
	}

	if resolve == nil {
		return nil, rpcError(strand.CodeInternal, "worktree resolver is not configured")
	}
	ops, err := resolve(ctx, request.Worktree, request.Method)
	if err != nil {
		return nil, err
	}
	switch request.Method {
	case strand.MethodCapabilities:
		result := strand.CapabilitiesResult{Writes: []strand.Method{}}
		if ops.Capabilities != nil {
			allowed, err := ops.Capabilities(ctx)
			if err != nil {
				return nil, err
			}
			if ops.Stage != nil && slices.Contains(allowed.Writes, strand.MethodStage) {
				result.Writes = append(result.Writes, strand.MethodStage)
			}
			if ops.Unstage != nil && slices.Contains(allowed.Writes, strand.MethodUnstage) {
				result.Writes = append(result.Writes, strand.MethodUnstage)
			}
			if ops.CommitPreview != nil && ops.Commit != nil && slices.Contains(allowed.Writes, strand.MethodCommit) {
				result.Writes = append(result.Writes, strand.MethodCommit)
			}
			if ops.Stash != nil && slices.Contains(allowed.Writes, strand.MethodStash) {
				result.Writes = append(result.Writes, strand.MethodStash)
			}
		}
		return result, nil
	case strand.MethodRepositoryInfo:
		if ops.RepositoryInfo != nil {
			return readResult(ops.RepositoryInfo(ctx))
		}
	case strand.MethodHistoryList:
		if ops.History != nil {
			return readResult(ops.History(ctx, history))
		}
	case strand.MethodChangesList:
		if ops.Changes != nil {
			return readResult(ops.Changes(ctx, changes))
		}
	case strand.MethodDiffGet:
		if ops.Diff != nil {
			return readResult(ops.Diff(ctx, diff))
		}
	case strand.MethodCommitPreview:
		if ops.CommitPreview != nil {
			return readResult(ops.CommitPreview(ctx))
		}
	case strand.MethodUpstreamStatus:
		if ops.UpstreamStatus != nil {
			result, err := ops.UpstreamStatus(ctx)
			if err != nil && len(result.Operations) == 0 {
				return nil, err
			}
			return result, err
		}
	case strand.MethodStage, strand.MethodUnstage:
		run := ops.Stage
		if request.Method == strand.MethodUnstage {
			run = ops.Unstage
		}
		if run != nil {
			result, err := run(ctx, stage)
			if err != nil && result.Staged == nil {
				return nil, err
			}
			return result, err
		}
	case strand.MethodCommit:
		if ops.Commit != nil {
			result, err := ops.Commit(ctx, commit)
			if err != nil && result == (strand.CommitResult{}) {
				return nil, err
			}
			return result, err
		}
	case strand.MethodStash:
		if ops.Stash != nil {
			result, err := ops.Stash(ctx, stash)
			if err != nil && result.Output == "" {
				return nil, err
			}
			return result, err
		}
	}
	return nil, rpcError(strand.CodeForbidden, "operation is not available for this worktree")
}

func readResult[T any](result T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return result, nil
}

func validPath(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.ContainsRune(path, 0)
}

func validPaths(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, path := range paths {
		if !validPath(path) {
			return false
		}
	}
	return true
}

func validRevision(revision string) bool {
	if revision == "" {
		return true
	}
	if len(revision) != 40 && len(revision) != 64 {
		return false
	}
	var digest [32]byte
	_, err := hex.Decode(digest[:], []byte(revision))
	return err == nil
}

func decodeObject(data []byte, target any) bool {
	data = bytes.TrimSpace(data)
	return len(data) != 0 && data[0] == '{' && json.Unmarshal(data, target) == nil
}

func rpcError(code strand.ErrorCode, message string) *strand.RPCError {
	return &strand.RPCError{Code: code, Message: message}
}

func publicError(err error) *strand.RPCError {
	if err == nil {
		return nil
	}
	if public, ok := errors.AsType[*strand.RPCError](err); ok && public != nil {
		return public
	}
	if public, ok := errors.AsType[strand.RPCError](err); ok {
		return &public
	}
	return rpcError(strand.CodeInternal, "worktree operation failed")
}

func statusFor(err *strand.RPCError) int {
	if err == nil {
		return http.StatusOK
	}
	switch err.Code {
	case strand.CodeUnsupportedVersion, strand.CodeInvalidRequest:
		return http.StatusBadRequest
	case strand.CodeUnknownMethod, strand.CodeNotFound:
		return http.StatusNotFound
	case strand.CodeForbidden:
		return http.StatusForbidden
	case strand.CodeConflict:
		return http.StatusConflict
	case strand.CodeOperationFailed:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

func reply(w http.ResponseWriter, status int, result any, err *strand.RPCError) {
	response := strand.Response{Version: strand.Version, Error: err}
	if result != nil {
		data, encodeErr := json.Marshal(result)
		if encodeErr == nil {
			response.Result = data
		} else {
			status = http.StatusInternalServerError
			response.Error = rpcError(strand.CodeInternal, "cannot encode operation result")
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
