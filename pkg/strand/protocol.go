// Package strand defines the versioned JSON RPC contract between Tug and Spool.
// It does not depend on a transport or a Git backend.
package strand

import "encoding/json"

const Version = 1

// Method identifies an operation and its Params and Result types.
type Method string

const (
	MethodCapabilities   Method = "capabilities"    // No params → CapabilitiesResult
	MethodRepositoryInfo Method = "repository.info" // No params → RepositoryInfoResult
	MethodHistoryList    Method = "history.list"    // HistoryParams → HistoryResult
	MethodChangesList    Method = "changes.list"    // ChangesParams → ChangesResult
	MethodDiffGet        Method = "diff.get"        // DiffParams → DiffResult
	MethodCommitPreview  Method = "commit.preview"  // No params → CommitPreviewResult
	MethodUpstreamStatus Method = "upstream.status" // No params → UpstreamResult

	MethodStage   Method = "stage"   // StageParams → StageResult
	MethodUnstage Method = "unstage" // StageParams → StageResult
	MethodCommit  Method = "commit"  // CommitParams → CommitResult
	MethodStash   Method = "stash"   // StashParams → OperationResult
	MethodPull    Method = "pull"    // No params → OperationResult
	MethodPush    Method = "push"    // No params → OperationResult
	MethodFetch   Method = "fetch"   // No params → UpstreamResult
)

// Request targets one worktree. Worktree is an opaque identifier assigned by
// the host, not a filesystem path. Params is a JSON object or is omitted for
// methods that take no parameters.
type Request struct {
	Version  int             `json:"version"`
	Worktree string          `json:"worktree"`
	Method   Method          `json:"method"`
	Params   json.RawMessage `json:"params,omitempty"`
}

// Response carries the method's result on success. A failure has Error set and
// may also carry a partial Result, such as output from a failed push or updated
// staged flags after a partial staging operation. Failure does not imply that
// the worktree is unchanged. Never blindly retry a write after losing a response.
type Response struct {
	Version int             `json:"version"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type ErrorCode string

const (
	CodeUnsupportedVersion ErrorCode = "unsupported_version"
	CodeUnknownMethod      ErrorCode = "unknown_method"
	CodeInvalidRequest     ErrorCode = "invalid_request"
	CodeNotFound           ErrorCode = "not_found"
	CodeForbidden          ErrorCode = "forbidden"
	CodeConflict           ErrorCode = "conflict"
	CodeOperationFailed    ErrorCode = "operation_failed"
	CodeInternal           ErrorCode = "internal"
)

// RPCError has a machine-readable code and a message safe to display to the
// caller. Clients can display the message even if they do not know the code.
type RPCError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

func (e RPCError) Error() string { return e.Message }

// CapabilitiesResult lists the write methods available to the authenticated
// caller for this worktree. An empty list grants no writes; clients ignore
// unknown entries and default to no writes before discovery. The host must
// authorize each request independently. Advertising fetch does not opt a client
// into automatic fetching.
type CapabilitiesResult struct {
	Writes []Method `json:"writes"`
}
