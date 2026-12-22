package visibility_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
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

// TestEntityChanges_ContentChanged: a body change is reported beside the
// summary, also when every property of the update is hidden, and names no
// hidden property. An update of hidden properties only stays withheld, also
// when a save hook made part of it. A record that does not tell reports none.
func TestEntityChanges_ContentChanged(t *testing.T) {
	src := &fakeEntries{}
	for i, summary := range []string{
		"updated",
		"updated; content",
		"updated: status; content",
		"updated: salary; content",
		"updated: salary",
		"updated; hook:hooks/pay.lua: salary",
		"updated: salary; hook:hooks/pay.lua: _run,salary",
		"updated: sync_hash; content",
		"updated: status; hook:hooks/pay.lua: salary",
		"rewrote mentions of SECRET-1 to SECRET-2",
	} {
		e := update(src, int64(i+1), "alice", i)
		e.Record.Summary = summary
		src.entries = append([]audit.Entry{e}, src.entries...)
	}
	present := visibility.ChangesPresentation{HideProperties: []string{"sync_hash"}}
	page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"},
		hiddenFields{"salary": true}, docQuery(20, present))
	require.NoError(t, err)
	type row struct {
		seq     int64
		summary string
		content bool
	}
	var got []row
	for _, c := range page {
		got = append(got, row{c.Seq, c.Summary, c.ContentChanged})
	}
	require.Equal(t, []row{
		{10, "updated", true},
		{9, "updated: status", false},
		{8, "updated", true},
		{4, "updated", true},
		{3, "updated: status", true},
		{2, "updated", true},
		{1, "updated", false},
	}, got)

	present.HideSystem = true
	src.entries = src.entries[:0]
	sys := update(src, 1, "system:scheduler", 1)
	sys.Record.Summary = "updated; content"
	src.entries = append(src.entries, sys)
	page, _, err = visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"},
		allFields{}, docQuery(20, present))
	require.NoError(t, err)
	require.Empty(t, page, "hide_system judges the actor, whatever changed")
}

// TestEntityChanges_CombinedContentChanged: a combined entry reports the body
// change of any record in it.
func TestEntityChanges_CombinedContentChanged(t *testing.T) {
	src := &fakeEntries{}
	body := update(src, 1, "alice", 1)
	body.Record.Summary = "updated; content"
	src.entries = []audit.Entry{update(src, 2, "alice", 2, "status"), body}
	page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"}, allFields{},
		docQuery(10, visibility.ChangesPresentation{MergeWindow: 5 * time.Minute}))
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, 2, page[0].Count)
	require.Equal(t, "updated: status", page[0].Summary)
	require.True(t, page[0].ContentChanged)
}

// TestEntityChanges_UnusualPropertyNames: a property name may hold spaces, any
// letter, a comma, a semicolon or a colon. A visible one is named as it is, an
// update of only a hidden one is withheld, and a list that cannot be read
// names nothing. The body change is reported in every case.
func TestEntityChanges_UnusualPropertyNames(t *testing.T) {
	hidden := hiddenFields{"secret note": true, "geheim é": true, "a,secret": true, "b; content": true, "c: d": true,
		"p,,q": true}
	for _, tc := range []struct {
		summary string
		want    string // "" when the update is withheld
		content bool
	}{
		{"updated: some property", "updated: some property", false},
		{"updated: some property; content", "updated: some property", true},
		{"updated: prioriteit é,status", "updated: prioriteit é,status", false},
		{"updated: secret note", "", false},
		{"updated: secret note; content", "updated", true},
		{"updated: secret note,status", "updated: status", false},
		{"updated: geheim é", "", false},
		{`updated: a\,secret`, "", false},
		{`updated: a\,secret; content`, "updated", true},
		{`updated: b\; content`, "", false},
		{"updated: status; hook:hooks/a b.lua: secret note", "updated: status", false},
		{"updated; hook:hooks/a.lua: secret note", "", false},
		{"updated; hook:hooks/a.lua: c: d", "", false},
		{"updated; content; hook:hooks/a.lua: secret note", "updated", true},
		{"updated: a,secret", "", false},
		{"updated: a,secret; content", "updated", true},
		{"updated: a,secret,status", "updated: status", false},
		{"updated: status; hook:hooks/a: b.lua: secret note", "", false},
		{"updated: status; content; hook:hooks/a: b.lua: secret note", "updated", true},
		{"updated: p,,q,status", "updated: status", false},
		{"updated: b;secret", "", false},
		{"updated: b;secret; content", "updated", true},
		{"updated: status, SECRET-1", "updated: status", false},
		{"updated; other", "", false},
		{`updated: a\\,status`, `updated: a\,status`, false},
		{`updated: x\\\,y; content`, `updated: x\,y`, true},
		{"updated: status,…; content", "updated: status", true},
	} {
		t.Run(tc.summary, func(t *testing.T) {
			src := &fakeEntries{}
			e := update(src, 1, "alice", 1)
			e.Record.Summary = tc.summary
			src.entries = []audit.Entry{e}
			page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"},
				hidden, declaring(docQuery(10, visibility.ChangesPresentation{}), hidden))
			require.NoError(t, err)
			if tc.want == "" {
				require.Empty(t, page)
				return
			}
			require.Len(t, page, 1)
			require.Equal(t, tc.want, page[0].Summary)
			require.Equal(t, tc.content, page[0].ContentChanged)
		})
	}
}

// declaring returns q with the names in hidden declared on the type.
func declaring(q visibility.ChangesQuery, hidden hiddenFields) visibility.ChangesQuery {
	q.Properties = slices.Sorted(maps.Keys(hidden))
	return q
}

// TestEntityChanges_SummaryAtTheLimit: a summary as long as a stored field may
// be is read as a cut one. Its last name is left out, with the entries before
// it that belong to the same declared name; the visible names before stay.
func TestEntityChanges_SummaryAtTheLimit(t *testing.T) {
	hidden := hiddenFields{"priority": true, "one,two,three": true}
	// fill returns names of "status" and one long visible name, so that the
	// text in front of end is cut right behind end.
	fill := func(start, end string) string {
		pad := audit.FieldLimit - len(start) - len(end) - len("status,,")
		return start + "status," + strings.Repeat("v", pad) + "," + end
	}
	for _, tc := range []struct {
		name, summary string
		last          string // the visible names besides status and the long one
		want, content bool
	}{
		{"in a name", fill("updated: ", "priori") + "ty", "", true, false},
		{"behind a name", fill("updated: ", "priority") + ",x", "", true, false},
		{"behind a comma", fill("updated: ", "whole,") + "priority", "whole", true, false},
		{"in the second part", fill("updated: ", "one,tw") + "o,three", "", true, false},
		{"behind the first part", fill("updated: ", "one,") + "two,three", "", true, false},
		{"behind the second part", fill("updated: ", "one,two") + ",three", "", true, false},
		{"in an escape", fill("updated: ", `one\`) + `,two\,three`, "", true, false},
		{"behind the body mark", fill("updated: ", "whole; content") + "; hook:hooks/a.lua: x", "whole", true, true},
		{"in the body mark", fill("updated: ", "whole,x; cont") + "ent", "whole", true, false},
		{"in the hook name", fill("updated: ", "whole; content; hook:hooks/a") + ".lua: x", "whole", true, true},
		{"in a hook property", fill("updated: ", "whole; content; hook:hooks/a.lua: priori") + "ty", "whole", true, true},
		{"only the cut name", "updated: " + strings.Repeat("p", audit.FieldLimit), "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &fakeEntries{}
			e := update(src, 1, "alice", 1)
			e.Record.Summary = tc.summary
			e.Record = audit.Prepare(e.Record)
			require.Len(t, []rune(e.Record.Summary), audit.FieldLimit)
			src.entries = []audit.Entry{e}
			page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"},
				hidden, declaring(docQuery(10, visibility.ChangesPresentation{}), hidden))
			require.NoError(t, err)
			if !tc.want {
				require.Empty(t, page)
				return
			}
			require.Len(t, page, 1)
			var rest []string
			for n := range strings.SplitSeq(strings.TrimPrefix(page[0].Summary, "updated: "), ",") {
				if n != "status" && !strings.HasPrefix(n, "vv") {
					rest = append(rest, n)
				}
			}
			require.Contains(t, page[0].Summary, "status")
			require.Equal(t, tc.last, strings.Join(rest, ","))
			require.Equal(t, tc.content, page[0].ContentChanged)
		})
	}
}

// countingFields counts the visibility questions a change list asks.
type countingFields struct {
	hiddenFields
	asked *int
}

func (c countingFields) FieldVisibleOnEveryRow(ctx context.Context, typ, property string) bool {
	*c.asked++
	return c.hiddenFields.FieldVisibleOnEveryRow(ctx, typ, property)
}

// TestEntityChanges_ManyNamesAskOncePerName: the questions grow with the
// number of listed names, not faster, and a declared name of many parts is
// still recognized.
func TestEntityChanges_ManyNamesAskOncePerName(t *testing.T) {
	names := make([]string, 507)
	for i := range names {
		names[i] = string(rune('a' + i%26))
	}
	long := strings.Join(names[26:234], ",")
	hidden := hiddenFields{long: true}
	src := &fakeEntries{}
	const records = 11
	for i := range int64(records) {
		src.entries = append(src.entries, update(src, records-i, "alice", int(records-i), names...))
	}
	asked := 0
	page, _, err := visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"},
		countingFields{hidden, &asked}, declaring(docQuery(records, visibility.ChangesPresentation{}), hidden))
	require.NoError(t, err)
	require.LessOrEqual(t, asked, records*len(names)+len(hidden))
	require.Len(t, page, records)
	require.NotEmpty(t, page[0].Summary)

	whole := update(src, 1, "alice", 1, append([]string{"status"}, names[26:234]...)...)
	src.entries = []audit.Entry{whole}
	page, _, err = visibility.EntityChanges(context.Background(), src, readableSet{"DOC-1": "doc"},
		hidden, declaring(docQuery(records, visibility.ChangesPresentation{}), hidden))
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, "updated: status", page[0].Summary)
}
