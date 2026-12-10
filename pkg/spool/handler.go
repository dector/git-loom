// Package spool adapts an application's Git operations to a Strand HTTP endpoint.
package spool

import (
	"bytes"
	"context"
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
// Spool. Stage receives literal paths, not Git pathspecs. The app must preserve
// that distinction when invoking its Git backend.
//
// A nil Capabilities function advertises no writes. When present it must report
// caller-specific permissions, and Spool filters out unimplemented operations.
// Nil History and Stage functions are unavailable to the caller.
type Operations struct {
	Capabilities func(context.Context) (strand.CapabilitiesResult, error)
	History      func(context.Context, strand.HistoryParams) (strand.HistoryResult, error)
	Stage        func(context.Context, strand.StageParams) (strand.StageResult, error)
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
	var stage strand.StageParams
	switch request.Method {
	case strand.MethodCapabilities:
		var params map[string]json.RawMessage
		if len(request.Params) != 0 && (!decodeObject(request.Params, &params) || len(params) != 0) {
			return nil, rpcError(strand.CodeInvalidRequest, "capabilities takes no parameters")
		}
	case strand.MethodHistoryList:
		if !decodeObject(request.Params, &history) {
			return nil, rpcError(strand.CodeInvalidRequest, "expected history parameters")
		}
	case strand.MethodStage:
		if !decodeObject(request.Params, &stage) || len(stage.Paths) == 0 {
			return nil, rpcError(strand.CodeInvalidRequest, "stage requires paths")
		}
		for _, path := range stage.Paths {
			if !fs.ValidPath(path) || path == "." || strings.ContainsRune(path, 0) {
				return nil, rpcError(strand.CodeInvalidRequest, "expected a literal worktree-relative path")
			}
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
		}
		return result, nil
	case strand.MethodHistoryList:
		if ops.History != nil {
			result, err := ops.History(ctx, history)
			if err != nil {
				return nil, err
			}
			return result, nil
		}
	case strand.MethodStage:
		if ops.Stage != nil {
			result, err := ops.Stage(ctx, stage)
			if err != nil && result.Staged == nil {
				return nil, err
			}
			return result, err
		}
	}
	return nil, rpcError(strand.CodeForbidden, "operation is not available for this worktree")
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
