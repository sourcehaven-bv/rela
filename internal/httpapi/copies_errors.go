package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// writeCopyError renders a kernel error. See [copiesHandler.invoke] for why
// the mapping is asymmetric.
func writeCopyError(w http.ResponseWriter, r *http.Request, err error) {
	if writeSnapshotError(w, r, err) {
		return
	}
	var forbidden *acl.ForbiddenError
	if errors.As(err, &forbidden) {
		if writeIdentityFaultDeny(w, r, forbidden) {
			return
		}
		writeV1Error(w, r, http.StatusForbidden, "forbidden",
			"Not permitted", forbidden.Decision.Reason)
		return
	}
	if writeFieldWriteRefused(w, r, err) {
		return
	}
	if errors.Is(err, entitymanager.ErrCopySourceMissing) {
		writeV1Error(w, r, http.StatusNotFound, "not_found",
			entityNotFoundTitle, "")
		return
	}
	if errors.Is(err, entitymanager.ErrEntityAlreadyExists) {
		writeV1Error(w, r, http.StatusConflict, "conflict",
			"Copy could not be applied", "the target id is already taken")
		return
	}
	for _, sentinel := range []error{
		entitymanager.ErrUnknownCopy, entitymanager.ErrCopyTargetRequired,
		entitymanager.ErrCopyTargetNotAllowed, entitymanager.ErrCopyTargetTypeMismatch,
	} {
		if errors.Is(err, sentinel) {
			writeV1Error(w, r, http.StatusUnprocessableEntity, "copy_failed",
				"Copy could not be applied", err.Error())
			return
		}
	}
	var verr *entitymanager.ValidationError
	if errors.As(err, &verr) {
		writeV1Error(w, r, http.StatusUnprocessableEntity, "validation_failed",
			"Copy target fails validation", verr.Error())
		return
	}
	if checked, ok := errors.AsType[*entitymanager.CopyCheckError](err); ok {
		writeCopyGuardFailed(w, r, checked)
		return
	}
	slog.Error("dataentry: copy invoke failed", "err", err)
	writeV1Error(w, r, http.StatusInternalServerError, "copy_failed",
		"Copy could not be applied", "check server logs")
}

// writeCopyGuardFailed answers a copy refused by its `guard.validations`
// with 422 `copy_guard_failed` and one error per finding: code `rule` for a
// violation or `rule_unchecked` for a rule that could not be judged, the
// rule's name as detail, and the message to show. The pointer is empty
// because a copy request carries no properties.
func writeCopyGuardFailed(w http.ResponseWriter, r *http.Request, checked *entitymanager.CopyCheckError) {
	problem := v1.Error{
		Type:     "https://rela.dev/errors/copy_guard_failed",
		Title:    "Copy refused",
		Status:   http.StatusUnprocessableEntity,
		Detail:   "the source does not meet the rules this copy requires",
		Instance: r.URL.Path,
		Errors:   make([]v1.FieldError, 0, len(checked.Findings)),
	}
	for _, f := range checked.Findings {
		code := "rule"
		if f.Unchecked {
			code = "rule_unchecked"
		}
		problem.Errors = append(problem.Errors, v1.FieldError{
			Code: code, Detail: f.Rule, Message: f.Message,
		})
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(problem)
}

func writeSnapshotError(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, entitymanager.ErrProjection) {
		writeV1Error(w, r, http.StatusUnprocessableEntity, "projection_invalid", "Projection refused", "Check selected fields, membership and approved version")
		return true
	}
	if errors.Is(err, entitymanager.ErrSnapshotConflict) {
		writeV1Error(w, r, http.StatusConflict, "snapshot_conflict", "The source or target changed", "Refresh before creating a snapshot")
		return true
	}
	return false
}
