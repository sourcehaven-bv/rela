package appbuild

import (
	"context"
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/lua"
)

type stubFileDetacher struct{ calls int }

func (s *stubFileDetacher) DetachFile(context.Context, lua.DetachFileRequest) (string, error) {
	s.calls++
	return "x.pdf", nil
}

func TestDetachFileHolder(t *testing.T) {
	ctx := context.Background()
	var nilHolder *detachFileHolder
	if _, err := nilHolder.DetachFile(ctx, lua.DetachFileRequest{}); !errors.Is(err, lua.ErrDetachFileUnavailable) {
		t.Errorf("nil holder: err = %v", err)
	}

	s := &Services{detachFile: &detachFileHolder{}}
	if _, err := s.detachFile.DetachFile(ctx, lua.DetachFileRequest{}); !errors.Is(err, lua.ErrDetachFileUnavailable) {
		t.Errorf("empty holder: err = %v", err)
	}
	if err := SetFileDetacher(s, nil); err == nil {
		t.Error("nil detacher accepted")
	}
	if err := SetFileDetacher(&Services{}, &stubFileDetacher{}); err == nil {
		t.Error("services without a holder accepted")
	}

	d := &stubFileDetacher{}
	if err := SetFileDetacher(s, d); err != nil {
		t.Fatal(err)
	}
	removed, err := s.detachFile.DetachFile(ctx, lua.DetachFileRequest{})
	if err != nil || removed != "x.pdf" || d.calls != 1 {
		t.Errorf("installed detacher: removed %q err %v calls %d", removed, err, d.calls)
	}
}
