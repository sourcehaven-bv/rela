package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/flowview"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// internalErrorText is the whole text of a tool result for an error that is
// not a client refusal. The cause goes to the server log.
const internalErrorText = "internal error; the cause is in the server log"

// requestError is a refusal of the call's own arguments, raised in this
// package. Its text names the arguments and schema values only, so
// [toolErrorResult] passes it on.
type requestError struct{ err error }

func (e *requestError) Error() string { return e.err.Error() }
func (e *requestError) Unwrap() error { return e.err }

// Refusal marks err as a refusal of the call whose text the client may read.
// A wiring site uses it for a service's typed refusals, which this package
// does not import. Nil: accepted, and returned as nil.
func Refusal(err error) error {
	if err == nil {
		return nil
	}
	return &requestError{err: err}
}

// refuse returns a [requestError] with text msg.
func refuse(msg string) error { return &requestError{err: errors.New(msg)} }

// refusef returns a [requestError] formatted by [fmt.Errorf]. A %w operand
// must itself be a client refusal: its text becomes the result's text.
func refusef(format string, args ...any) error {
	return &requestError{err: fmt.Errorf(format, args...)}
}

// toolErrorResult is the error result of a failed tool call (BUG-M480G3G).
// A client refusal ([isClientError]) keeps its text, so the model can
// correct its call. Any other error, such as a store or database fault,
// goes to the log and the result says only [internalErrorText]: over remote
// MCP the text would reach the client, and a backend error can name the
// tenant schema, a table or a SQLSTATE.
func toolErrorResult(ctx context.Context, err error) *mcpgo.CallToolResult {
	if isClientError(err) {
		return errorResult(err.Error())
	}
	slog.ErrorContext(ctx, "mcp: tool call failed", "error", err)
	return errorResult(internalErrorText)
}

// protocolError is the error a handler returns to the SDK, which sends its
// text as a JSON-RPC error: a prompt or resource read, or a tool call that
// fails outside its result. It applies the rule of [toolErrorResult].
func protocolError(ctx context.Context, err error) error {
	if isClientError(err) {
		return err
	}
	slog.ErrorContext(ctx, "mcp: request failed", "error", err)
	return errors.New(internalErrorText)
}

// clientErrorSentinels are the sentinel errors [isClientError] accepts
// beyond the classes of [entitymanager.ClassifyCreateError].
var clientErrorSentinels = []error{
	entitymanager.ErrTypeImmutable,
	entitymanager.ErrFaceImmutable,
	entitymanager.ErrRelationFaceRequired,
	entitymanager.ErrRowOp,
	entitymanager.ErrConcurrentChange,
	entitymanager.ErrRelationTriggerCheck,
	entitymanager.ErrTriggerDepthExceeded,
	entitymanager.ErrRelationNotFound,
	entitymanager.ErrHasRelations,
	entitymanager.ErrRenameNotSupported,
	entitymanager.ErrRenameBlocked,
	entitymanager.ErrRelationNotOrderable,
	entitymanager.ErrInvalidOrderPosition,
	entitymanager.ErrOrderRefNotSibling,
	entitymanager.ErrUnknownConversion,
	entitymanager.ErrConversionSourceMismatch,
	entitymanager.ErrConversionInvalid,
	entitymanager.ErrConversionFaceFamily,
	entitymanager.ErrConversionSourceChanged,
	entity.ErrRowOpsShape,
	transitions.ErrIllegalTransition,
	store.ErrConflictBlock,
	errIdentityUnresolved,
	errUnsupportedFilter,
	search.ErrText,
	errFilterNotAnswerable,
	attachment.ErrNoFileToDetach,
	flowview.ErrNotFound,
	flowview.ErrConflict,
	flowview.ErrForbidden,
	flowview.ErrInvalid,
}

// isClientError reports whether err is a refusal of the call itself: a bad
// argument, or a schema, ACL, face, state-machine or relation rule the
// caller can act on. Such an error's text names schema and request values
// only. It mirrors the data-entry API's write-refusal set (BUG-E3V44J) and
// adds the refusals only MCP raises. A before-save hook failure is not a
// refusal: its text is whatever the hook's script produced.
func isClientError(err error) bool {
	if err == nil || errors.Is(err, entitymanager.ErrHookFailed) {
		return false
	}
	if entitymanager.ClassifyCreateError(err) != entitymanager.CreateErrUnknown {
		return true
	}
	for _, sentinel := range clientErrorSentinels {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return isErrorAs[*requestError](err) ||
		isErrorAs[*comments.OpError](err) ||
		isErrorAs[*script.ActionError](err) ||
		isErrorAs[*proposer.RefusedError](err) ||
		isErrorAs[*writemode.RefusedError](err) ||
		isErrorAs[*proposer.AlreadyProposedError](err) ||
		isErrorAs[*visibility.AmbiguousAddressError](err) ||
		isErrorAs[*acl.ForbiddenError](err) ||
		isErrorAs[*affordances.FieldWriteError](err) ||
		isErrorAs[*entitymanager.AnchorBlockedError](err) ||
		isErrorAs[*entitymanager.ComputedWriteError](err) ||
		isErrorAs[*entitymanager.CardinalityError](err) ||
		isErrorAs[*metamodel.ValidationError](err) ||
		isErrorAs[*metamodel.AbstractTypeError](err) ||
		isErrorAs[store.UniquePropertyError](err)
}

// isErrorAs reports whether err holds an error of type T.
func isErrorAs[T error](err error) bool {
	_, ok := errors.AsType[T](err)
	return ok
}

// unexpectedErrorResult is the result of a fault with no request context,
// such as a marshal error: it is logged and answered as [internalErrorText].
func unexpectedErrorResult(err error) *mcpgo.CallToolResult {
	slog.Error("mcp: tool call failed", "error", err)
	return errorResult(internalErrorText)
}
