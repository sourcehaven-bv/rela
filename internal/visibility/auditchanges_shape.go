package visibility

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// changeEntry is one entry of a change list while a page is built: the
// reader's view of its newest record and, per record it stands for, the
// properties that record names, newest first.
type changeEntry struct {
	rec     ChangeRecord
	members []changeMember
}

// changeMember is one record of an entry and the properties the reader may
// see it name.
type changeMember struct {
	seq   int64
	time  time.Time
	names []string
	// content reports that the record changed the body.
	content bool
}

func memberOf(rec ChangeRecord, names []string) changeMember {
	return changeMember{seq: rec.Seq, time: rec.Time, names: names, content: rec.ContentChanged}
}

func newEntry(rec ChangeRecord, names []string) *changeEntry {
	return &changeEntry{rec: rec, members: []changeMember{memberOf(rec, names)}}
}

// joins reports whether rec, older than every record of c, may be combined
// into c: both are entity updates by the same user, tool and trigger kind,
// and c still spans at most within with rec in it.
func (c *changeEntry) joins(rec ChangeRecord, within time.Duration) bool {
	if within <= 0 || c.rec.Op != audit.OpUpdateEntity || rec.Op != audit.OpUpdateEntity {
		return false
	}
	if c.rec.User != rec.User || c.rec.Tool != rec.Tool || c.rec.Trigger != rec.Trigger {
		return false
	}
	return c.rec.Time.Sub(rec.Time) <= within
}

// add combines rec, the next older record, into c.
func (c *changeEntry) add(rec ChangeRecord, names []string) {
	c.members = append(c.members, memberOf(rec, names))
}

// oldestSeq is the seq of the oldest record c stands for, the cursor of the
// page that ends with c.
func (c *changeEntry) oldestSeq() int64 { return c.members[len(c.members)-1].seq }

// names returns the properties any record of c names, sorted.
func (c *changeEntry) names() []string {
	var out []string
	for _, m := range c.members {
		for _, n := range m.names {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	slices.Sort(out)
	return out
}

// finishEntries turns the entries of a page into records: a combined entry
// gets its count, first record and the union of its properties, and with
// [ChangesPresentation.IncludeValues] every update gets its fields, with the
// values the reader may see read in one batch.
func finishEntries(
	ctx context.Context, src AuditEntries, fields FieldVisibility, q ChangesQuery, entries []*changeEntry,
) ([]ChangeRecord, error) {
	var values map[int64][]audit.FieldChange
	if q.Present.IncludeValues {
		var err error
		if values, err = src.Values(ctx, valueSeqs(entries)); err != nil {
			return nil, err
		}
	}
	out := make([]ChangeRecord, 0, len(entries))
	for _, c := range entries {
		rec := c.rec
		names := c.names()
		if n := len(c.members); n > 1 {
			oldest := c.members[n-1]
			first := oldest.time
			rec.Count, rec.FirstSeq, rec.FirstTime = n, oldest.seq, &first
			if len(names) > 0 {
				rec.Summary = updatedPrefix + strings.Join(names, ",")
			}
			rec.ContentChanged = slices.ContainsFunc(c.members, func(m changeMember) bool { return m.content })
		}
		if q.Present.IncludeValues && len(names) > 0 {
			rec.Fields = c.fields(ctx, fields, rec.Subject, names, values)
		}
		out = append(out, rec)
	}
	return out, nil
}

// valueSeqs returns the seqs of the records whose values a page may show.
func valueSeqs(entries []*changeEntry) []int64 {
	var seqs []int64
	for _, c := range entries {
		for _, m := range c.members {
			if len(m.names) > 0 {
				seqs = append(seqs, m.seq)
			}
		}
	}
	return seqs
}

// fields returns c's changed properties. A property carries values only
// when the reader may see its past values on every row of the type, and the
// log kept them for both the oldest and the newest record of c that names
// it: the old value is the oldest one's, the new value the newest one's.
func (c *changeEntry) fields(
	ctx context.Context, fv FieldVisibility, subject *audit.Subject, names []string,
	values map[int64][]audit.FieldChange,
) []ChangedField {
	out := make([]ChangedField, 0, len(names))
	for _, name := range names {
		f := ChangedField{Name: name}
		if subject != nil && fv.FieldValueVisibleOnEveryRow(ctx, subject.Type, name) {
			f.Values = c.valuesOf(name, values)
		}
		out = append(out, f)
	}
	return out
}

// valuesOf returns the old and new value of name across c, or nil when
// either end was not kept.
func (c *changeEntry) valuesOf(name string, values map[int64][]audit.FieldChange) *FieldValues {
	var newest, oldest *audit.FieldChange
	for _, m := range c.members {
		if !slices.Contains(m.names, name) {
			continue
		}
		fc := keptChange(values[m.seq], name)
		if fc == nil {
			return nil
		}
		if newest == nil {
			newest = fc
		}
		oldest = fc
	}
	if newest == nil {
		return nil
	}
	return &FieldValues{Old: oldest.Old, New: newest.New}
}

// keptChange returns the kept change of name among changes, or nil when
// there is none or its values were elided.
func keptChange(changes []audit.FieldChange, name string) *audit.FieldChange {
	for i := range changes {
		if changes[i].Name == name {
			if changes[i].Elided || changes[i].Old == nil || changes[i].New == nil {
				return nil
			}
			return &changes[i]
		}
	}
	return nil
}
