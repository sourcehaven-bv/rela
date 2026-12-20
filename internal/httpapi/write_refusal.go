package httpapi

import (
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// writeRefusalSentinels are the sentinel errors [isWriteRefusal] accepts
// beyond the classes of [entitymanager.ClassifyCreateError].
var writeRefusalSentinels = []error{
	entitymanager.ErrTypeImmutable,
	entitymanager.ErrFaceImmutable,
	entitymanager.ErrRelationFaceRequired,
	entitymanager.ErrRowOp,
	entitymanager.ErrConcurrentChange,
	entitymanager.ErrRelationTriggerCheck,
	entitymanager.ErrTriggerDepthExceeded,
	transitions.ErrIllegalTransition,
	store.ErrConflictBlock,
}

// isWriteRefusal reports whether err is the write path refusing the request
// itself: a schema, face, state-machine or relation rule the caller can act
// on. Such an error's text names schema and request values only, so it may
// be the detail of a 422. Any other error, such as a store or database
// fault, is a server error for [writeInternalError] (BUG-E3V44J).
func isWriteRefusal(err error) bool {
	if err == nil {
		return false
	}
	if entitymanager.ClassifyCreateError(err) != entitymanager.CreateErrUnknown {
		return true
	}
	for _, sentinel := range writeRefusalSentinels {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return isErrorAs[*entitymanager.ComputedWriteError](err) ||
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
