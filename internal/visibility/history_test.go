package visibility_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// cannedHistory serves fixed snapshots per state ref (`ID` or `ID@face`).
type cannedHistory map[string][]store.VersionSnapshot

func (h cannedHistory) ListVersions(_ context.Context, ref entity.Ref) ([]store.VersionMeta, error) {
	var out []store.VersionMeta
	for _, s := range h[ref.String()] {
		out = append(out, s.VersionMeta)
	}
	return out, nil
}

func (h cannedHistory) GetVersion(_ context.Context, ref entity.Ref, n int) (*store.VersionSnapshot, error) {
	vs := h[ref.String()]
	if n < 1 || n > len(vs) {
		return nil, store.ErrNotFound
	}
	return &vs[n-1], nil
}

// historicalRedactor hides salary, and only on a historical subject, so a
// test can tell the snapshot was redacted with the marker.
type historicalRedactor struct{}

func (historicalRedactor) HiddenProperties(ctx context.Context, _ *entity.Entity) map[string]struct{} {
	if affordances.IsHistoricalSubject(ctx) {
		return map[string]struct{}{"salary": {}}
	}
	return nil
}

func version(n int, typ string, op store.VersionOp, face entity.Face) store.VersionSnapshot {
	return store.VersionSnapshot{
		VersionMeta: store.VersionMeta{Version: n, Op: op, Type: typ, Face: face,
			CreatedAt: time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC)},
		Content:    "then",
		Properties: map[string]any{"title": "old", "salary": "1"},
	}
}

func historyFixture(t *testing.T) (*visibility.ScriptReader, *visibility.UnrestrictedReader, cannedHistory) {
	t.Helper()
	st := memstore.New()
	for _, id := range []string{"TKT-1", "TKT-2"} {
		e := entity.New(id, "ticket")
		e.SetString("title", "now")
		if err := st.CreateEntity(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	policy, err := visibility.NewPolicyReader(idGate{id: "TKT-1"}, historicalRedactor{}, st)
	if err != nil {
		t.Fatal(err)
	}
	script, err := visibility.NewScriptReader(policy, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := cannedHistory{"TKT-1": {
		version(1, "ticket", store.VersionOpCreate, ""),
		version(2, "other", store.VersionOpUpdate, ""),
		version(3, "ticket", store.VersionOpUpdate, "draft"),
		version(4, "ticket", store.VersionOpPurge, ""),
	}}
	world := visibility.WorldOf(store.TrivialScope())
	return script.WithWorld(world), visibility.Unrestricted(st).WithWorld(world), h
}

func TestHistory_WithoutHistoryIsUnsupported(t *testing.T) {
	script, unrestricted, _ := historyFixture(t)
	ctx := context.Background()
	for name, read := range map[string]func() error{
		"script list":       func() error { _, err := script.EntityVersions(ctx, "TKT-1"); return err },
		"script get":        func() error { _, _, err := script.EntityVersion(ctx, "TKT-1", 1); return err },
		"unrestricted list": func() error { _, err := unrestricted.EntityVersions(ctx, "TKT-1"); return err },
		"unrestricted get":  func() error { _, _, err := unrestricted.EntityVersion(ctx, "NOPE-1", 1); return err },
	} {
		if err := read(); !errors.Is(err, store.ErrHistoryUnsupported) {
			t.Errorf("%s: err = %v, want ErrHistoryUnsupported", name, err)
		}
	}
}

func TestHistory_ScriptReaderGatesAndRedacts(t *testing.T) {
	script, _, h := historyFixture(t)
	r := script.WithHistory(h, nil, nil)
	ctx := context.Background()

	metas, err := r.EntityVersions(ctx, "TKT-1")
	if err != nil || len(metas) != 4 {
		t.Fatalf("EntityVersions = %d, %v; want 4", len(metas), err)
	}
	if _, hiddenErr := r.EntityVersions(ctx, "TKT-2"); !errors.Is(hiddenErr, store.ErrNotFound) {
		t.Errorf("hidden entity: err = %v, want ErrNotFound", hiddenErr)
	}

	e, meta, err := r.EntityVersion(ctx, "TKT-1", 1)
	if err != nil {
		t.Fatalf("EntityVersion: %v", err)
	}
	if meta.Version != 1 || e.GetString("title") != "old" || e.Content != "then" || !e.UpdatedAt.Equal(meta.CreatedAt) {
		t.Errorf("version 1 = %+v (meta %+v)", e, meta)
	}
	if _, ok := e.Properties["salary"]; ok {
		t.Error("salary served: the snapshot was not redacted as a historical subject")
	}

	for n, why := range map[int]string{2: "other type", 3: "other face", 4: "purge row"} {
		if _, _, err := r.EntityVersion(ctx, "TKT-1", n); !errors.Is(err, visibility.ErrVersionUnreadable) {
			t.Errorf("version %d (%s): err = %v, want ErrVersionUnreadable", n, why, err)
		}
	}
	if _, _, err := r.EntityVersion(ctx, "TKT-1", 9); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such version: err = %v, want ErrNotFound", err)
	}
	if _, _, err := r.EntityVersion(ctx, "TKT-2", 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("hidden entity: err = %v, want ErrNotFound", err)
	}
}

func TestHistory_UnrestrictedServesWholeSnapshot(t *testing.T) {
	_, unrestricted, h := historyFixture(t)
	r := unrestricted.WithHistory(h, nil, nil)
	ctx := context.Background()
	if metas, err := r.EntityVersions(ctx, "TKT-1"); err != nil || len(metas) != 4 {
		t.Fatalf("EntityVersions = %d, %v", len(metas), err)
	}
	e, _, err := r.EntityVersion(ctx, "TKT-1", 1)
	if err != nil || e.GetString("salary") != "1" {
		t.Fatalf("EntityVersion = %+v, %v; want salary kept", e, err)
	}
}

func TestHistory_DenyReaderMisses(t *testing.T) {
	ctx := context.Background()
	if _, err := (visibility.DenyReader{}).EntityVersions(ctx, "TKT-1"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("EntityVersions err = %v", err)
	}
	if _, _, err := (visibility.DenyReader{}).EntityVersion(ctx, "TKT-1", 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("EntityVersion err = %v", err)
	}
}

// cannedTags resolves tags from a fixed map keyed `ref|name` to an ordinal
// in hist, and records which refs it was asked about.
type cannedTags struct {
	tags  map[string]int
	hist  cannedHistory
	asked []string
}

func (c *cannedTags) VersionByTag(
	ctx context.Context, ref entity.Ref, name store.VersionTagName,
) (*store.VersionSnapshot, error) {
	c.asked = append(c.asked, ref.String())
	n, ok := c.tags[ref.String()+"|"+name.String()]
	if !ok {
		return nil, store.ErrNotFound
	}
	return c.hist.GetVersion(ctx, ref, n)
}

func (c *cannedTags) TaggedEntities(context.Context, store.VersionTagName, string) ([]store.TaggedEntity, error) {
	return nil, nil
}

func tagName(t *testing.T, s string) store.VersionTagName {
	t.Helper()
	n, err := store.ParseVersionTagName(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestVersionByTag_WithoutTagsIsUnsupported(t *testing.T) {
	script, unrestricted, h := historyFixture(t)
	ctx := context.Background()
	name := tagName(t, "reviewed")
	for label, read := range map[string]func() error{
		"script, no tags": func() error {
			_, _, err := script.WithHistory(h, nil, nil).VersionByTag(ctx, "TKT-1", name)
			return err
		},
		"script, no history": func() error {
			_, _, err := script.WithHistory(nil, &cannedTags{}, nil).VersionByTag(ctx, "TKT-1", name)
			return err
		},
		"unrestricted, no tags": func() error {
			_, _, err := unrestricted.WithHistory(h, nil, nil).VersionByTag(ctx, "TKT-1", name)
			return err
		},
	} {
		if err := read(); !errors.Is(err, store.ErrHistoryUnsupported) {
			t.Errorf("%s: err = %v, want ErrHistoryUnsupported", label, err)
		}
	}
}

// TestVersionByTag_ScriptReaderGatesAndRedacts pins that a hidden entity is
// indistinguishable from a missing one, and from a missing tag: the same
// error, and the tag lookup never runs for the hidden entity.
func TestVersionByTag_ScriptReaderGatesAndRedacts(t *testing.T) {
	script, _, h := historyFixture(t)
	h["TKT-2"] = []store.VersionSnapshot{version(1, "ticket", store.VersionOpCreate, "")}
	tags := &cannedTags{tags: map[string]int{
		"TKT-1|reviewed": 1,
		"TKT-1|purged":   4,
		"TKT-2|reviewed": 1,
	}, hist: h}
	r := script.WithHistory(h, tags, nil)
	ctx := context.Background()

	e, meta, err := r.VersionByTag(ctx, "TKT-1", tagName(t, "reviewed"))
	if err != nil {
		t.Fatalf("VersionByTag: %v", err)
	}
	if meta.Version != 1 || e.GetString("title") != "old" {
		t.Errorf("tagged version = %+v (meta %+v)", e, meta)
	}
	if _, ok := e.Properties["salary"]; ok {
		t.Error("salary served: the tagged snapshot was not redacted as a historical subject")
	}

	tags.asked = nil
	misses := []struct {
		name, addr, tag string
	}{
		{"hidden entity", "TKT-2", "reviewed"},
		{"missing entity", "NOPE-1", "reviewed"},
		{"missing tag", "TKT-1", "absent"},
	}
	var first error
	for _, m := range misses {
		_, _, err := r.VersionByTag(ctx, m.addr, tagName(t, m.tag))
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", m.name, err)
			continue
		}
		if first == nil {
			first = err
		} else if err.Error() != first.Error() {
			t.Errorf("%s: err %q differs from %q", m.name, err, first)
		}
	}
	if _, _, err := r.VersionByTag(ctx, "TKT-1", tagName(t, "purged")); !errors.Is(err, visibility.ErrVersionUnreadable) {
		t.Errorf("tag on a purged version: err = %v, want ErrVersionUnreadable", err)
	}
	for _, ref := range tags.asked {
		if ref == "TKT-2" {
			t.Error("the tag lookup ran for an entity the gate hides")
		}
	}
}

func TestVersionByTag_UnrestrictedAndDeny(t *testing.T) {
	_, unrestricted, h := historyFixture(t)
	tags := &cannedTags{tags: map[string]int{"TKT-1|reviewed": 1}, hist: h}
	ctx := context.Background()
	e, _, err := unrestricted.WithHistory(h, tags, nil).VersionByTag(ctx, "TKT-1", tagName(t, "reviewed"))
	if err != nil || e.GetString("salary") != "1" {
		t.Fatalf("unrestricted VersionByTag = %+v, %v; want salary kept", e, err)
	}
	if _, _, err := (visibility.DenyReader{}).VersionByTag(ctx, "TKT-1", tagName(t, "reviewed")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("DenyReader err = %v", err)
	}
}

// declaredTypes is a schema that declares ticket (with title and salary)
// and other, but not the former type names "task" and "chore".
type declaredTypes struct{}

func (declaredTypes) HasEntityType(name string) bool { return name == "ticket" || name == "other" }

func (declaredTypes) HasEntityProperty(entityType, property string) bool {
	return entityType == "ticket" && (property == "title" || property == "salary")
}

// TestHistory_FormerTypeVersion pins which versions of another type than the
// live row are served: only of a type the schema no longer declares, only
// with a schema, and only of the live entity's own lifecycle.
func TestHistory_FormerTypeVersion(t *testing.T) {
	script, unrestricted, _ := historyFixture(t)
	former := version(1, "task", store.VersionOpCreate, "")
	former.Properties["legacy"] = "x"
	h := cannedHistory{"TKT-1": {
		former,
		version(2, "other", store.VersionOpUpdate, ""),
		version(3, "ticket", store.VersionOpUpdate, ""),
	}}
	ctx := context.Background()

	r := script.WithHistory(h, nil, declaredTypes{})
	e, meta, err := r.EntityVersion(ctx, "TKT-1", 1)
	if err != nil {
		t.Fatalf("former type: %v", err)
	}
	if e.Type != "task" || meta.Type != "task" || e.GetString("title") != "old" {
		t.Errorf("former type version = %+v (meta %+v)", e, meta)
	}
	if _, ok := e.Properties["salary"]; ok {
		t.Error("salary served: the former-type version was not redacted as a historical subject")
	}
	if _, ok := e.Properties["legacy"]; ok {
		t.Error("legacy served: a property the live type does not declare was not dropped")
	}
	if !slices.Equal(e.Redacted, []string{"legacy", "salary"}) {
		t.Errorf("Redacted = %v, want the dropped and the redacted property", e.Redacted)
	}
	tagged := &cannedTags{tags: map[string]int{"TKT-1|base": 1}, hist: h}
	te, _, err := script.WithHistory(h, tagged, declaredTypes{}).VersionByTag(ctx, "TKT-1", tagName(t, "base"))
	if err != nil || te.Type != "task" || te.GetString("salary") != "" || te.GetString("legacy") != "" {
		t.Errorf("former type by tag = %+v, %v", te, err)
	}
	if _, _, declaredErr := r.EntityVersion(ctx, "TKT-1", 2); !errors.Is(declaredErr, visibility.ErrVersionUnreadable) {
		t.Errorf("declared other type: err = %v, want ErrVersionUnreadable", declaredErr)
	}

	ue, _, err := unrestricted.WithHistory(h, nil, declaredTypes{}).EntityVersion(ctx, "TKT-1", 1)
	if err != nil || ue.Type != "task" || ue.GetString("salary") != "1" {
		t.Errorf("unrestricted former type = %+v, %v", ue, err)
	}

	if _, _, err := script.WithHistory(h, nil, nil).EntityVersion(ctx, "TKT-1", 1); !errors.Is(err, visibility.ErrVersionUnreadable) {
		t.Errorf("no schema: err = %v, want ErrVersionUnreadable", err)
	}

	deleted := version(2, "task", store.VersionOpDelete, "")
	reused := cannedHistory{"TKT-1": {former, deleted, version(3, "ticket", store.VersionOpCreate, "")}}
	rr := script.WithHistory(reused, nil, declaredTypes{})
	if _, _, err := rr.EntityVersion(ctx, "TKT-1", 1); !errors.Is(err, visibility.ErrVersionUnreadable) {
		t.Errorf("earlier lifecycle: err = %v, want ErrVersionUnreadable", err)
	}
}

// TestHistory_FormerTypeNeedsAMigratedTypeChange pins which lineages show a
// data migration changing the type: only updates after the version, and the
// type change itself an update. A conversion records a rename, and a create,
// delete or purge row may hide an earlier entity whose id was reused.
func TestHistory_FormerTypeNeedsAMigratedTypeChange(t *testing.T) {
	script, _, _ := historyFixture(t)
	ctx := context.Background()
	at := func(n int, typ string, op store.VersionOp) store.VersionSnapshot {
		return version(n, typ, op, "")
	}
	tests := []struct {
		name   string
		lineup []store.VersionSnapshot
		n      int
		served bool
	}{
		{"renamed twice, first name", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "chore", store.VersionOpUpdate),
			at(3, "ticket", store.VersionOpUpdate)}, 1, true},
		{"renamed twice, second name", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "chore", store.VersionOpUpdate),
			at(3, "ticket", store.VersionOpUpdate)}, 2, true},
		{"converted", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "task", store.VersionOpRename),
			at(3, "ticket", store.VersionOpUpdate)}, 1, false},
		{"migrated, then converted", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "chore", store.VersionOpUpdate),
			at(3, "ticket", store.VersionOpRename)}, 1, false},
		{"migrated, then renamed without a type change", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "chore", store.VersionOpUpdate),
			at(3, "chore", store.VersionOpRename)}, 1, true},
		{"type changed by a rename row", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "ticket", store.VersionOpRename)}, 1, false},
		{"id reused after a delete", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "task", store.VersionOpDelete),
			at(3, "ticket", store.VersionOpCreate)}, 1, false},
		{"delete row purged away", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "task", store.VersionOpPurge),
			at(3, "ticket", store.VersionOpCreate)}, 1, false},
		{"purge after the type change", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "ticket", store.VersionOpUpdate),
			at(3, "ticket", store.VersionOpPurge)}, 1, false},
		{"type change not captured yet", []store.VersionSnapshot{
			at(1, "task", store.VersionOpCreate), at(2, "task", store.VersionOpUpdate)}, 1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := script.WithHistory(cannedHistory{"TKT-1": tc.lineup}, nil, declaredTypes{})
			_, _, err := r.EntityVersion(ctx, "TKT-1", tc.n)
			switch {
			case tc.served && err != nil:
				t.Errorf("err = %v, want the version served", err)
			case !tc.served && !errors.Is(err, visibility.ErrVersionUnreadable):
				t.Errorf("err = %v, want ErrVersionUnreadable", err)
			}
		})
	}
}
