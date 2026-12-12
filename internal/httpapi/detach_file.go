package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/attachment"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// opDetachFile names rela.detach_file in its messages and log lines.
const opDetachFile = "detach_file"

// fileDetacher is rela.detach_file (TKT-M15XZBL): it removes one file from a
// face's file property, as the ctx principal, like the HTTP delete.
//
// It runs the chain [attachFiler] runs up to the write: the request state a
// script context lacks ([bindScriptRequestState]) and the write preflight
// ([scriptWriteTarget]), the same check the delete route makes. Then
// [attachment.Service.DetachFile] removes the name from the face's value
// and deletes the bytes only when no other face references them. The
// entitymanager records the property write, as for the delete route.
//
// A type of its own rather than App methods: App is at its plimsoll method
// cap.
type fileDetacher struct {
	a *App
}

// newFileDetacher returns the detacher over a.
//
// Nil: a nil App, or one without its attachment handler, is rejected.
func newFileDetacher(a *App) (fileDetacher, error) {
	switch {
	case a == nil:
		return fileDetacher{}, errors.New("dataentry: newFileDetacher: app is required")
	case a.attachments == nil:
		return fileDetacher{}, errors.New("dataentry: newFileDetacher: attachment handler is required")
	}
	return fileDetacher{a: a}, nil
}

// FileDetacher returns rela.detach_file over a, for a host that runs scripts
// outside the data-entry app's own actions (see appbuild.SetFileDetacher).
func FileDetacher(a *App) (lua.FileDetacher, error) {
	return newFileDetacher(a)
}

// actionFileDetacher is the detacher an action script gets, or nil when a
// collaborator is missing, which leaves the binding absent. The missing
// collaborator is logged: it is a wiring fault, not a script error.
func actionFileDetacher(a *App) lua.FileDetacher {
	fd, err := newFileDetacher(a)
	if err != nil {
		slog.Warn("detach_file unavailable to actions", "err", err)
		return nil
	}
	return fd
}

// DetachFile implements [lua.FileDetacher]. Errors are written for the
// script author, as for [attachFiler.AttachFile].
func (fd fileDetacher) DetachFile(ctx context.Context, req lua.DetachFileRequest) (string, error) {
	ctx, err := bindScriptRequestState(ctx, fd.a, opDetachFile)
	if err != nil {
		return "", err
	}
	s := fd.a.State()
	target, err := scriptWriteTarget(ctx, fd.a, s, opDetachFile, req.Entity, req.Property)
	if err != nil {
		return "", err
	}
	svc, err := fd.a.attachments.attachmentService(s)
	if err != nil {
		slog.Warn("detach_file: attachment service unavailable", "err", err)
		return "", errors.New(opDetachFile + ": removing the attachment failed; see the server log")
	}
	propDef := filePropertyDef(s, target.Type, req.Property)
	removed, err := svc.DetachFile(ctx, target, propDef, req.Property, req.Filename)
	if err != nil {
		return "", describeDetachFailure(target.Ref().String(), req.Property, err)
	}
	return removed, nil
}

// describeDetachFailure turns a failed [attachment.Service.DetachFile] into
// the script's message. addr is the resolved face, as [storeScriptFile]
// names it. A cancelled script gets the context error; an error that may
// name internals goes to the log.
func describeDetachFailure(addr, property string, err error) error {
	var (
		fe *acl.ForbiddenError
		fw *affordances.FieldWriteError
		ve *entitymanager.ValidationError
	)
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", opDetachFile, err)
	case errors.Is(err, attachment.ErrNoFileToDetach):
		return fmt.Errorf("%s: %w", opDetachFile, err)
	case errors.Is(err, attachment.ErrBusy):
		return errors.New(opDetachFile + ": another write to this property is in progress; retry later")
	case errors.As(err, &fe):
		return fmt.Errorf("%s: permission denied to update %q: %s", opDetachFile, addr, fe.Decision.Reason)
	case errors.As(err, &fw):
		return fmt.Errorf("%s: property %q of %q cannot be changed: %s",
			opDetachFile, property, addr, fw.Reason)
	case errors.As(err, &ve):
		return fmt.Errorf("%s: %w", opDetachFile, ve)
	case errors.Is(err, store.ErrNotFound):
		return describeWriteRefusal(opDetachFile, addr, property, errWriteTargetNotFound)
	default:
		slog.Warn("detach_file: write failed", "err", err)
		return errors.New(opDetachFile + ": removing the attachment failed; see the server log")
	}
}
