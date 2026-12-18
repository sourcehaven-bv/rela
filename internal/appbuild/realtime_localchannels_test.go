//go:build !postgres && !memorybackend

// The tests in this file assemble twice over in-memory stores and expect
// what the first assembly wrote to its channel store to reach the second.
// That holds where the channel store is kept in the project directory. The
// postgres build keeps channels in the database of a pgstore and, over
// another store, in memory, so these fixtures do not apply to it.

package appbuild_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/channels"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// Boot refuses a realtime.yaml that changes the anchor or cardinality of a
// channel type the channel store has recorded. TestCheckChannelTypeRecords
// pins that the check writes nothing.
func TestRealtime_BootRefusesRecordedShapeChange(t *testing.T) {
	root := realtimeProject(t, map[string]string{"realtime.yaml": realtimeYAML})
	base, err := realtimeBase(t, root)
	require.NoError(t, err)
	st := memstore.New()
	svc, err := base.Assemble(st, search.New(st, search.NewLinearSearch()), nil, nil)
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, appbuild.Channels(svc).RecordTypes(ctx, map[string]channels.TypeRecord{
		"room": {Anchor: channels.AnchorFamily, Cardinality: channels.CardinalityMany},
	}))
	require.NoError(t, svc.Close())

	_, err = base.Assemble(st, search.New(st, search.NewLinearSearch()), nil, nil)
	require.ErrorContains(t, err, "channel_types.room.cardinality: cannot change from many to one")
}

// A type record written by a release before cardinality was kept (here the
// file store's anchor-modes file) does not refuse boot: its cardinality is
// unknown and matches the configured one. Its anchor mode is still checked.
func TestRealtime_BootAcceptsLegacyTypeRecord(t *testing.T) {
	root := realtimeProject(t, map[string]string{"realtime.yaml": realtimeYAML})
	legacy := filepath.Join(root, ".rela", "channels", "_types", "anchor-modes.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0o755))
	require.NoError(t, os.WriteFile(legacy, []byte("room: family\n"), 0o644))
	base, err := realtimeBase(t, root)
	require.NoError(t, err)

	svc := realtimeServices(t, base)
	got, err := appbuild.Channels(svc).TypeRecords(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]channels.TypeRecord{
		"room": {Anchor: channels.AnchorFamily, Cardinality: channels.CardinalityUnknown},
	}, got)
	require.NoError(t, svc.Close())

	require.NoError(t, os.WriteFile(legacy, []byte("room: face\n"), 0o644))
	st := memstore.New()
	_, err = base.Assemble(st, search.New(st, search.NewLinearSearch()), nil, nil)
	require.ErrorContains(t, err, "channel_types.room.anchor: cannot change from face to family")
	require.NotContains(t, err.Error(), "channel_types.room.cardinality", "an unknown cardinality is not a change")
}

// TestChannelService_DegradedRefusesConditions pins AC4 through the real
// wiring: an acl.yaml reload that hides the field a lifecycle condition
// reads makes realtime.yaml invalid, the successor keeps the previous
// config in degraded mode, and the operation is then neither offered nor
// allowed, although the condition would hold on the stored entity.
func TestChannelService_DegradedRefusesConditions(t *testing.T) {
	t.Parallel()
	open := `roles:
  reader:
    read: ["*"]
assignments:
  alice: reader
`
	root := realtimeProject(t, map[string]string{
		"schema.yaml": serviceSchema, "realtime.yaml": conditionRealtimeYAML, "acl.yaml": open,
	})
	st := memstore.New()
	ctx := context.Background()
	require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: "DOC-1", Type: "doc",
		Properties: map[string]any{"title": "One", "owner": "alice"}}))
	assemble := func(base *appbuild.SharedBase) *appbuild.Services {
		t.Helper()
		svc, err := base.Assemble(st, search.New(st, search.NewLinearSearch()), nil, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = svc.Close() })
		return svc
	}

	base, err := realtimeBase(t, root)
	require.NoError(t, err)
	origin := assemble(base)
	cs := appbuild.ChannelService(origin)
	_, err = cs.Post(bindAt(dataEntryUser("alice"), t, origin), doc1Room, note("x"))
	require.NoError(t, err)
	head, err := cs.Head(bindAt(dataEntryUser("alice"), t, origin), doc1Room)
	require.NoError(t, err)
	require.Equal(t, []string{"close"}, head.Actions.Lifecycle, "the condition holds before the reload")

	// alice now sees only the owner of a doc: the title is hidden from her.
	writeProjectFile(t, root, "acl.yaml", `roles:
  reader:
    read: ["*"]
    visible:
      doc: [{field: owner}]
assignments:
  alice: reader
`)
	next, err := realtimeBase(t, root, appbuild.WithRealtimeFallback(origin))
	require.NoError(t, err)
	svc := assemble(next)
	snap := appbuild.Realtime(svc).Load()
	require.True(t, snap.Degraded)
	require.ErrorContains(t, snap.Problem, "visible: grant in acl.yaml restricts")

	cs = appbuild.ChannelService(svc)
	head, err = cs.Head(bindAt(dataEntryUser("alice"), t, svc), doc1Room)
	require.NoError(t, err)
	require.Empty(t, head.Actions.Lifecycle)
	_, err = cs.Lifecycle(bindAt(dataEntryUser("alice"), t, svc), doc1Room, "close")
	requireStatus(t, err, http.StatusForbidden)
	d, _ := errors.AsType[*realtime.DenialError](err)
	require.Equal(t, realtime.TypeLifecycleDenied, d.Type)
	require.Contains(t, d.Title, "degraded")
}

// TestChannelService_RefTurnedPlainIsRefused pins that once a post has
// recorded a ref property, neither a hot reload nor a boot accepts a
// realtime.yaml that declares that property as another type: the stored
// entity ids would render to every reader as plain text.
func TestChannelService_RefTurnedPlainIsRefused(t *testing.T) {
	t.Parallel()
	root := realtimeProject(t, map[string]string{"realtime.yaml": serviceRealtimeYAML, "schema.yaml": serviceSchema})
	base, err := realtimeBase(t, root, appbuild.WithACL(acl.NopACL{}))
	require.NoError(t, err)
	st := memstore.New()
	ctx := context.Background()
	require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: "DOC-1", Type: "doc",
		Properties: map[string]any{"title": "One", "owner": "alice"}}))
	svc, err := base.Assemble(st, search.New(st, search.NewLinearSearch()), nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	_, err = appbuild.ChannelService(svc).Post(dataEntryUser("alice"), doc1Room, note("x"))
	require.NoError(t, err)

	plain := strings.Replace(serviceRealtimeYAML, "about: { type: ref, to: [doc] }", "about: { type: string }", 1)
	require.NotEqual(t, serviceRealtimeYAML, plain)
	writeProjectFile(t, root, "realtime.yaml", plain)
	holder := appbuild.Realtime(svc)
	require.ErrorContains(t, holder.Reload(ctx), "cannot change from ref")

	again, err := realtimeBase(t, root, appbuild.WithACL(acl.NopACL{}))
	require.NoError(t, err)
	st2 := memstore.New()
	_, err = again.Assemble(st2, search.New(st2, search.NewLinearSearch()), nil, nil)
	require.ErrorContains(t, err, "cannot change from ref")
}
