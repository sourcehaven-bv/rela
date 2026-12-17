package visibility_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

var shapeT0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// update is an update_entity record of DOC-1 by user at minute min, naming
// props, with its kept values: each prop from "<prop>-<seq-1>" to
// "<prop>-<seq>".
func update(src *fakeEntries, seq int64, user string, minute int, props ...string) audit.Entry {
	e := entityEntry(seq, audit.OpUpdateEntity, "doc")
	e.Record.Principal = principal.Principal{User: user, Tool: principal.ToolDataEntry}
	e.Record.Time = shapeT0.Add(time.Duration(minute) * time.Minute)
	e.Record.Summary = "updated: " + join(props)
	oldProps, newProps := map[string]any{}, map[string]any{}
	for _, p := range props {
		oldProps[p] = p + "-" + itoa(seq-1)
		newProps[p] = p + "-" + itoa(seq)
	}
	if src.values == nil {
		src.values = map[int64][]audit.FieldChange{}
	}
	src.values[seq] = audit.FieldChanges(oldProps, newProps, props)
	return e
}

func join(ps []string) string { return strings.Join(ps, ",") }

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func docQuery(limit int, p visibility.ChangesPresentation) visibility.ChangesQuery {
	return visibility.ChangesQuery{Ref: entity.Ref{ID: "DOC-1"}, Type: "doc", Limit: limit, Live: true, Present: p}
}

func values(before, after string) *visibility.FieldValues {
	return &visibility.FieldValues{Old: json.RawMessage(`"` + before + `"`), New: json.RawMessage(`"` + after + `"`)}
}

// TestEntityChanges_ValuesOfVisibleFieldsOnly: an update shows the old and
// new value of a field the reader may see, and only the name of one whose
// past values are hidden. A field hidden outright is not named at all, and
// its values never reach the JSON (TKT-60J7BMC).
func TestEntityChanges_ValuesOfVisibleFieldsOnly(t *testing.T) {
	src := &fakeEntries{}
	src.entries = []audit.Entry{update(src, 2, "alice", 1, "salary", "status", "title")}
	fields := valueFields{hidden: map[string]bool{"salary": true}, noValues: map[string]bool{"title": true}}
	page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, fields,
		docQuery(10, visibility.ChangesPresentation{IncludeValues: true}))
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, "updated: status,title", page[0].Summary)
	require.Equal(t, []visibility.ChangedField{
		{Name: "status", Values: values("status-1", "status-2")},
		{Name: "title"},
	}, page[0].Fields)
	body, err := json.Marshal(page)
	require.NoError(t, err)
	require.NotContains(t, string(body), "salary")
	require.NotContains(t, string(body), "title-")
	require.Equal(t, 1, src.valueReads, "values are read in one batch per page")
}

// TestEntityChanges_ElidedOrMissingValues: a value the log did not keep
// leaves the field named without values.
func TestEntityChanges_ElidedOrMissingValues(t *testing.T) {
	src := &fakeEntries{}
	src.entries = []audit.Entry{update(src, 3, "alice", 2, "status"), update(src, 2, "alice", 1, "body")}
	src.values[2] = []audit.FieldChange{{Name: "body", Elided: true}}
	delete(src.values, 3)
	page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, allFields{},
		docQuery(10, visibility.ChangesPresentation{IncludeValues: true}))
	require.NoError(t, err)
	require.Equal(t, []visibility.ChangedField{{Name: "status"}}, page[0].Fields)
	require.Equal(t, []visibility.ChangedField{{Name: "body"}}, page[1].Fields)
}

// TestEntityChanges_Combines: consecutive updates by one user within the
// window are one entry with the oldest old value and the newest new value;
// another user, a gap past the window, or another trigger kind starts a new
// entry.
func TestEntityChanges_Combines(t *testing.T) {
	src := &fakeEntries{}
	auto := update(src, 6, "alice", 13, "status")
	auto.Record.TriggeredBy = "automation:close"
	src.entries = []audit.Entry{
		auto,
		update(src, 5, "alice", 12, "status"),
		update(src, 4, "alice", 11, "title"),
		update(src, 3, "alice", 10, "status"),
		update(src, 2, "bob", 9, "status"),
		update(src, 1, "bob", 1, "status"),
	}
	page, next, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, allFields{},
		docQuery(10, visibility.ChangesPresentation{MergeWindow: 5 * time.Minute, IncludeValues: true}))
	require.NoError(t, err)
	require.Zero(t, next)
	require.Equal(t, []int64{6, 5, 2, 1}, changeSeqs(page))

	alice := page[1]
	require.Equal(t, 3, alice.Count)
	require.Equal(t, int64(3), alice.FirstSeq)
	require.Equal(t, shapeT0.Add(10*time.Minute), *alice.FirstTime)
	require.Equal(t, "updated: status,title", alice.Summary)
	require.Equal(t, []visibility.ChangedField{
		{Name: "status", Values: values("status-2", "status-5")},
		{Name: "title", Values: values("title-3", "title-4")},
	}, alice.Fields)
	require.Zero(t, page[0].Count, "a single record is not marked combined")
}

// TestEntityChanges_CombinedPageCursor: a full page ends only after a record
// that does not join its last entry, and the cursor is that entry's oldest
// record, so the next page does not repeat or split it.
func TestEntityChanges_CombinedPageCursor(t *testing.T) {
	src := &fakeEntries{}
	src.entries = []audit.Entry{
		update(src, 5, "bob", 20, "status"),
		update(src, 4, "alice", 12, "status"),
		update(src, 3, "alice", 11, "status"),
		update(src, 2, "alice", 10, "status"),
		update(src, 1, "carol", 1, "status"),
	}
	q := docQuery(2, visibility.ChangesPresentation{MergeWindow: 5 * time.Minute})
	page, next, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, allFields{}, q)
	require.NoError(t, err)
	require.Equal(t, []int64{5, 4}, changeSeqs(page))
	require.Equal(t, 3, page[1].Count)
	require.Equal(t, int64(2), next)
	require.Nil(t, page[1].Fields, "no fields without show_values")

	q.Before = next
	page, next, err = visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, allFields{}, q)
	require.NoError(t, err)
	require.Equal(t, []int64{1}, changeSeqs(page))
	require.Zero(t, next)
}

// TestEntityChanges_HideSystemAndProperties: the presentation leaves out a
// system actor's records and the hidden properties of an update, and an
// update of hidden properties only.
func TestEntityChanges_HideSystemAndProperties(t *testing.T) {
	src := &fakeEntries{}
	src.entries = []audit.Entry{
		update(src, 5, "system:scheduler", 5, "status"),
		update(src, 4, "integration:basecamp", 4, "status"),
		update(src, 3, principal.IDPWebhookPrefix+"user.updated", 3, "status"),
		update(src, 2, "alice", 2, "sync_hash"),
		update(src, 1, "alice", 1, "status", "sync_hash"),
	}
	page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, allFields{},
		docQuery(10, visibility.ChangesPresentation{HideSystem: true, HideProperties: []string{"sync_hash"}}))
	require.NoError(t, err)
	require.Equal(t, []int64{1}, changeSeqs(page))
	require.Equal(t, "updated: status", page[0].Summary)
}

// valueFields names every field but hidden, and shows past values of every
// named field but noValues.
type valueFields struct{ hidden, noValues map[string]bool }

func (v valueFields) FieldVisibleOnEveryRow(_ context.Context, _, p string) bool { return !v.hidden[p] }

func (v valueFields) FieldValueVisibleOnEveryRow(_ context.Context, _, p string) bool {
	return !v.hidden[p] && !v.noValues[p]
}
