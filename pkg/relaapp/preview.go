package relaapp

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
)

// WithPreview opens a disposable copy of the document the host checked.
// The original is never passed to the writable backend. Close removes
// the copy after all requests have drained.
func WithPreview(info ProjectInfo) LocalOption {
	return func(o *localOptions) { o.preview = &info }
}

func openPreview(ctx context.Context, opener Opener, path string, expected *ProjectInfo) (*LocalProject, error) {
	if expected.Preview == nil {
		return nil, errors.New("expected a preview document")
	}
	scratch, err := os.MkdirTemp("", "rela-preview-*")
	if err != nil {
		return nil, err
	}
	dst := filepath.Join(scratch, "preview.rela")
	if err = copyPreview(ctx, path, dst, expected); err != nil {
		return nil, errors.Join(err, os.RemoveAll(scratch))
	}
	p, err := OpenLocal(ctx, opener, dst)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(scratch))
	}
	p.scratch = scratch
	return p, nil
}

func copyPreview(ctx context.Context, src, dst string, expected *ProjectInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	const private = 0o600
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, private)
	if err != nil {
		return err
	}
	_, writeErr := out.ReadFrom(in)
	if copyErr := errors.Join(writeErr, out.Close()); copyErr != nil {
		return copyErr
	}
	info, err := InspectProject(ctx, dst)
	if err != nil {
		return err
	}
	if info.Preview == nil || *info.Preview != *expected.Preview || !bytes.Equal(info.App, expected.App) {
		return errors.New("preview changed while opening")
	}
	return nil
}
