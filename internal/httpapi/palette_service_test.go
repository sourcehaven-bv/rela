package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// TestPaletteService_SaveRejectsInvalid pins that an invalid palette is
// refused with uihost.ErrInvalidPalette, which the UI maps to 400, and that
// nothing is stored or published. Palette values end up in CSS.
func TestPaletteService_SaveRejectsInvalid(t *testing.T) {
	mem := storage.NewMemFS()
	if err := mem.MkdirAll("/root", 0o755); err != nil {
		t.Fatal(err)
	}
	rfs, err := rooted.New(mem, "/root")
	if err != nil {
		t.Fatal(err)
	}
	kv := state.NewFSKV(rfs)
	svc, err := newPaletteService(kv, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := svc.Resolved()

	bad := &PaletteConfig{}
	bad.Accent = "red;}body{x"
	err = svc.Save(context.Background(), nil, bad)
	if !errors.Is(err, uihost.ErrInvalidPalette) {
		t.Fatalf("Save = %v, want ErrInvalidPalette", err)
	}
	if svc.UserPalette() != nil {
		t.Error("an invalid palette was published")
	}
	if svc.Resolved() != before {
		t.Error("the resolved palette changed after a refused save")
	}
	if _, err := kv.Get(context.Background(), userPaletteFile); err == nil {
		t.Error("an invalid palette was persisted")
	}
}
