package appbuild

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/Sourcehaven-BV/rela/internal/lua"
)

// detachFileHolder backs rela.detach_file on the script runtimes appbuild
// builds: schedules, flow steps and background automations (TKT-M15XZBL).
// It is late-bound for the reason [attachRenderHolder] is, and the host
// installs the detacher with [SetFileDetacher]. Until then, and in a host
// with no data-entry app, every call answers [lua.ErrDetachFileUnavailable].
//
// Nil: accepted by the method, which answers like an empty holder; the
// constructors never leave it nil, as for [attachRenderHolder].
type detachFileHolder struct {
	d atomic.Pointer[fileDetacherBox]
}

// fileDetacherBox lets an interface value sit behind an atomic pointer.
type fileDetacherBox struct{ lua.FileDetacher }

// DetachFile forwards to the installed detacher.
func (h *detachFileHolder) DetachFile(ctx context.Context, req lua.DetachFileRequest) (string, error) {
	if h == nil {
		return "", lua.ErrDetachFileUnavailable
	}
	box := h.d.Load()
	if box == nil {
		return "", lua.ErrDetachFileUnavailable
	}
	return box.DetachFile(ctx, req)
}

// SetFileDetacher installs the detacher behind rela.detach_file for the
// scripts s runs. The data-entry host calls it once its app is built. A
// package function because Services is at its plimsoll cap.
//
// Nil: rejected, because it would make the binding fail at first use rather
// than at wiring.
func SetFileDetacher(s *Services, d lua.FileDetacher) error {
	if d == nil {
		return errors.New("appbuild: SetFileDetacher: detacher is required")
	}
	if s.detachFile == nil {
		return errors.New("appbuild: SetFileDetacher: services were not fully assembled")
	}
	s.detachFile.d.Store(&fileDetacherBox{d})
	return nil
}
