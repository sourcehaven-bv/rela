package entitymanager

import (
	"context"
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

type alwaysHook struct{ ran bool }

func (h *alwaysHook) Has(string) bool { return true }

func (h *alwaysHook) BeforeSave(context.Context, string, map[string]any, map[string]any) (SaveHookChange, error) {
	h.ran = true
	return SaveHookChange{Name: "x.lua"}, nil
}

func TestRunSaveHook_RefusedInsideTx(t *testing.T) {
	h := &alwaysHook{}
	m := &Manager{deps: Deps{TxHooks: TxHooks{Save: h}}}
	ctx := store.ContextWithTxView(context.Background(), memstore.New())
	_, err := runSaveHook(ctx, m, entity.New("R-1", "requirement"), nil)
	if !errors.Is(err, ErrHookFailed) || h.ran {
		t.Errorf("err = %v, ran = %v", err, h.ran)
	}
}

func TestRunSaveHook_CascadeSkips(t *testing.T) {
	h := &alwaysHook{}
	m := &Manager{deps: Deps{TxHooks: TxHooks{Save: h}}, cascadeWrite: true}
	if _, err := runSaveHook(context.Background(), m, entity.New("R-1", "requirement"), nil); err != nil || h.ran {
		t.Errorf("err = %v, ran = %v", err, h.ran)
	}
}
