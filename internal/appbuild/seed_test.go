package appbuild_test

import (
	"context"
	"maps"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// seedEntity stores a fixture entity directly in the store of svc, without
// ACL, validation or automations. Fixtures go through the store rather than
// into entity files, because only the default build reads entity files.
func seedEntity(tb testing.TB, svc *appbuild.Services, id, typ string, props map[string]any) {
	tb.Helper()
	e := entity.New(id, typ)
	maps.Copy(e.Properties, props)
	if err := svc.Store().CreateEntity(context.Background(), e); err != nil {
		tb.Fatalf("seed %s %s: %v", typ, id, err)
	}
}

// seedRelation stores a fixture relation the way [seedEntity] stores an
// entity.
func seedRelation(tb testing.TB, svc *appbuild.Services, from, typ, to string) {
	tb.Helper()
	key := entity.RelationKey{From: from, Type: typ, To: to}
	if _, err := svc.Store().CreateRelation(context.Background(), key, &store.RelationData{}); err != nil {
		tb.Fatalf("seed %s --%s--> %s: %v", from, typ, to, err)
	}
}
