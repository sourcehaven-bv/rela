package visibility

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// ChangeOps are the audit ops a per-entity change list shows: the writes that
// changed an entity or one of its relations. Every other op stays out,
// because it records a read, a refusal, an operator action or a record that
// is not about the entity's content. TestChangeOpsClassifyEveryOp fails for
// an op that is in neither this list nor its exclusions.
var ChangeOps = []string{
	audit.OpCreateEntity,
	audit.OpUpdateEntity,
	audit.OpDeleteEntity,
	audit.OpRenameEntity,
	audit.OpConvertEntity,
	audit.OpRestoreEntity,
	audit.OpPurgeDeletedEntity,
	audit.OpCopyState,
	audit.OpAttachRender,
	audit.OpCreateRelation,
	audit.OpUpdateRelation,
	audit.OpDeleteRelation,
}

// AuditEntries is the ungated audit source [EntityChanges] reads: one face
// of an entity's records, newest first, paged by seq, the record that
// began that face's latest lifecycle, and the property values kept beside
// records ([audit.Record.Values]). sqlaudit.Log implements it.
type AuditEntries interface {
	ForEntity(ctx context.Context, q audit.SubjectQuery, before int64, limit int) ([]audit.Entry, error)
	LifecycleStart(ctx context.Context, q audit.SubjectQuery) (audit.Entry, bool, error)
	Values(ctx context.Context, seqs []int64) (map[int64][]audit.FieldChange, error)
}

// ReadableIDs answers which of ids the principal may read some face of, with
// each one's type. [Resolver.ReadableTypes] implements it.
type ReadableIDs interface {
	ReadableTypes(ctx context.Context, ids []string) (map[string]string, error)
}

// FieldVisibility answers whether the principal sees a property on every
// row of a type. A change list names a changed property only when it does,
// because a summary that names a hidden property tells when its value
// changed.
//
// FieldValueVisibleOnEveryRow answers the same under the rules of a
// historical snapshot. A change list shows a past value only when it holds.
type FieldVisibility interface {
	FieldVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
	FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
}

// ChangeRecord is one entry of an entity's change list as a reader may see
// it. It is built field by field from an audit record, never copied, so a
// field the record gains later stays off this view until it is added here.
//
// Summary is kept only in a shape that names no entity (property, type and
// face names are configuration, not data); Trigger is the kind of what
// caused the write, with an automation or schedule name but no entity id.
type ChangeRecord struct {
	Seq     int64          `json:"seq"`
	Time    time.Time      `json:"time"`
	Op      string         `json:"op"`
	Subject *audit.Subject `json:"subject,omitempty"`
	Before  *audit.Subject `json:"before,omitempty"`
	After   *audit.Subject `json:"after,omitempty"`
	User    string         `json:"user,omitempty"`
	Tool    string         `json:"tool,omitempty"`
	Summary string         `json:"summary,omitempty"`
	Trigger string         `json:"trigger,omitempty"`
	// ContentChanged reports that an update changed the body. Summary does
	// not say it. Absent when the record does not tell: updates recorded
	// before TKT-HRNROME do not, except a body rewrite made by a rename,
	// which is always marked.
	ContentChanged bool `json:"content_changed,omitempty"`
	// Count is the number of records a combined entry stands for; absent
	// for a single record. Seq and Time are then the newest record's, and
	// FirstSeq and FirstTime the oldest's.
	Count     int        `json:"count,omitempty"`
	FirstSeq  int64      `json:"first_seq,omitempty"`
	FirstTime *time.Time `json:"first_time,omitempty"`
	// Fields lists the properties an update changed, the same names as
	// Summary, when the change list shows values. A field carries Values
	// only where the reader may see them and the log kept them.
	Fields []ChangedField `json:"fields,omitempty"`
}

// ChangedField is one property an update entry changed.
type ChangedField struct {
	Name string `json:"name"`
	// Values is absent when the old and new value are not shown: hidden from
	// the reader, too large to keep, or written before values were kept.
	Values *FieldValues `json:"values,omitempty"`
}

// FieldValues is a property's value before and after an entry, as JSON;
// null for an unset property.
type FieldValues struct {
	Old json.RawMessage `json:"old"`
	New json.RawMessage `json:"new"`
}

// ChangesPresentation shapes a change list for one entity type, from the
// operator's configuration (TKT-60J7BMC). It only leaves records out or
// combines the ones the reader may see; the ACL gate runs first and is not
// affected by it.
type ChangesPresentation struct {
	// MergeWindow combines consecutive updates by the same user, tool and
	// trigger into one entry while it spans at most this long. Zero
	// combines nothing.
	MergeWindow time.Duration
	// HideProperties are left out of update entries; an update left with
	// no property is left out.
	HideProperties []string
	// HideSystem leaves out records written by a system actor
	// ([SystemActor]).
	HideSystem bool
	// IncludeValues adds [ChangeRecord.Fields] with old and new values.
	IncludeValues bool
}

// ChangesQuery names the entity face whose changes [EntityChanges] reads.
type ChangesQuery struct {
	Ref  entity.Ref
	Type string
	// Before is the page cursor: the seq of the last record of the previous
	// page, or 0 for the newest page.
	Before int64
	// Limit is the page size; [EntityChanges] refuses one below 1.
	Limit int
	// Live reports that q.Ref is a live entity of q.Type. A deleted face
	// is shown only when the log holds the record that started it as q.Type.
	Live bool
	// Present shapes the list; the zero value shows every record the
	// reader may see, one entry each, without values.
	Present ChangesPresentation
	// Properties are the declared property names of q.Type. A list entry that
	// belongs to one of them the reader may not see is left out of a summary.
	Properties []string
}

// SystemActor reports whether user is a system actor rather than a person:
// a reserved identity (`system:*`, `integration:*`) or a legacy identity provider
// webhook (`webhook:<event>`).
func SystemActor(user string) bool {
	return principal.IsReserved(user)
}

// changeScanRounds caps the source reads one page makes while records it
// may not show fill the reads. Past the cap the page is served short, with
// a cursor, so a page costs at most this many source reads and one
// readability batch per read.
const changeScanRounds = 4

// EntityChanges returns one page of the changes of q.Ref, newest first, and
// the cursor of the next page (0 when there is none).
//
// The caller has already decided that the principal may see q.Ref's
// history; this function decides which records of it the principal may see.
//
// The page is empty unless the record that started q.Ref's latest
// lifecycle started it as q.Type, or, when no such record is kept, q.Ref is
// live. So a deleted id of another type is never served under q.Type,
// whatever relation records name it.
//
// A record of a relation rela manages itself (a `_` relation type, such as a
// flow run's `_carries`) is left out: it is bookkeeping, not a change the
// reader made or can act on. So is a renumber of the siblings of a moved
// relation (trigger `renumber:`), and an update whose changed properties the
// reader does not see on every row of the type, or that are managed, unless it
// also changed the body: even a
// bare "updated" would tell when a hidden value changed (BUG-XR1DUQA).
//
// A record is shown only when every other entity it names (a relation's far
// end) is readable to the principal now, by one [ReadableIDs] batch per
// source read. The earlier id of a rename or conversion into q.Ref is this
// entity's own earlier name, so it needs no check; the later id of a rename
// away from q.Ref is checked. An entity record must be of q.Type and
// at q.Ref's face, and a relation must leave q.Ref from q.Ref's face, so a
// record of another type or face that held the id is never shown. A record
// of a hidden or deleted far end is left out entirely, as the live relation
// list leaves out a hidden neighbor. So is an edge into q.Ref from one face
// of another entity, because readability is answered per id, not per face.
//
// Records left out do not shorten a page while the source has more: the
// page reads on, up to [changeScanRounds] reads. A full page returns a
// cursor only once a later record it would show is found, so Load more does
// not come back empty. Past that cap the cursor is the seq of the last
// record read, which may be one left out. It tells only that a record the
// principal may not see exists at that position.
func EntityChanges(
	ctx context.Context, src AuditEntries, readable ReadableIDs, fields FieldVisibility, q ChangesQuery,
) ([]ChangeRecord, int64, error) {
	if q.Limit < 1 {
		return nil, 0, fmt.Errorf("visibility: change list limit %d is below 1", q.Limit)
	}
	eq := audit.SubjectQuery{ID: q.Ref.ID, Face: q.Ref.Face.String(), Ops: ChangeOps}
	if ok, err := startedAs(ctx, src, eq, q); err != nil || !ok {
		return nil, 0, err
	}
	gate := newNameGate(ctx, fields, q)
	var out []*changeEntry
	before := q.Before
	for range changeScanRounds {
		entries, err := src.ForEntity(ctx, eq, before, q.Limit+1)
		if err != nil {
			return nil, 0, err
		}
		shown, err := showable(ctx, readable, q, entries)
		if err != nil {
			return nil, 0, err
		}
		for _, e := range shown {
			rec, names, ok := changeRecord(ctx, gate, e, q.Present)
			if !ok {
				continue
			}
			if n := len(out); n > 0 && out[n-1].joins(rec, q.Present.MergeWindow) {
				out[n-1].add(rec, names)
				continue
			}
			if len(out) == q.Limit {
				page, err := finishEntries(ctx, src, fields, q, out)
				return page, out[len(out)-1].oldestSeq(), err
			}
			out = append(out, newEntry(rec, names))
		}
		if len(entries) <= q.Limit {
			page, err := finishEntries(ctx, src, fields, q, out)
			return page, 0, err
		}
		before = entries[len(entries)-1].Seq
	}
	// The scan stopped at its cap with more to read: continue after the
	// last record read, shown or not. A combined entry may go on on the
	// next page, as a second entry.
	page, err := finishEntries(ctx, src, fields, q, out)
	return page, before, err
}

// startedAs reports whether q.Ref's change list may be served as q.Type: the
// record that started its latest lifecycle started an entity of q.Type at
// q.Ref's face, or there is no such record and q.Ref is live.
func startedAs(ctx context.Context, src AuditEntries, eq audit.SubjectQuery, q ChangesQuery) (bool, error) {
	start, found, err := src.LifecycleStart(ctx, eq)
	if err != nil {
		return false, err
	}
	if !found {
		return q.Live, nil
	}
	r := start.Record
	for _, s := range []*audit.Subject{r.Subject, r.After} {
		if audit.StartsLifecycle(r, s) && s.IsEntity() && s.ID == q.Ref.ID {
			return s.Type == q.Type && s.Face == eq.Face, nil
		}
	}
	return false, nil
}

// showable returns the entries of page the principal may see.
func showable(ctx context.Context, readable ReadableIDs, q ChangesQuery, page []audit.Entry) ([]audit.Entry, error) {
	others := make([][]string, len(page))
	var all []string
	for i, e := range page {
		others[i] = otherIDs(e.Record, q.Ref.ID)
		all = append(all, others[i]...)
	}
	types := map[string]string{}
	if len(all) > 0 {
		var err error
		if types, err = readable.ReadableTypes(ctx, all); err != nil {
			return nil, err
		}
	}
	shown := page[:0:0]
	for i, e := range page {
		if !aboutEntity(e.Record, q) || !atFace(e.Record, q) {
			continue
		}
		ok := true
		for _, id := range others[i] {
			if _, readable := types[id]; !readable {
				ok = false
				break
			}
		}
		if ok {
			shown = append(shown, e)
		}
	}
	return shown, nil
}

// aboutEntity reports whether rec is an entity or relation record that names
// q.Ref.ID, with every entity subject naming it of q.Type.
func aboutEntity(rec audit.Record, q ChangesQuery) bool {
	named := false
	for _, s := range []*audit.Subject{rec.Subject, rec.Before, rec.After} {
		if s == nil {
			continue
		}
		switch {
		case s.IsEntity():
			if s.ID == q.Ref.ID {
				if s.Type != q.Type && !isConversionBefore(rec, s) {
					return false
				}
				named = true
			}
		case s.IsRelation():
			if entity.IsManagedName(s.RelationType) {
				return false
			}
			if s.FromID == q.Ref.ID || s.ToID == q.Ref.ID {
				named = true
			}
		default:
			return false
		}
	}
	return named
}

// atFace reports whether rec names q.Ref.ID only at q.Ref's face: every
// entity subject with that id is at the face (a conversion's Before names
// the face it left), and a relation leaves it from that face or from no
// recorded face. A relation into q.Ref must leave its tail from no recorded
// face, since readability is answered per id, not per face.
func atFace(rec audit.Record, q ChangesQuery) bool {
	face := q.Ref.Face.String()
	for _, s := range []*audit.Subject{rec.Subject, rec.Before, rec.After} {
		if s == nil {
			continue
		}
		switch {
		case s.IsEntity():
			if s.ID == q.Ref.ID && s.Face != face && !isConversionBefore(rec, s) {
				return false
			}
		case s.IsRelation():
			if s.FromID == q.Ref.ID && s.FromFace != "" && s.FromFace != face {
				return false
			}
			if s.FromID != q.Ref.ID && s.FromFace != "" {
				return false
			}
		}
	}
	return true
}

// isConversionBefore reports whether s is the Before of a conversion, which
// names the entity's earlier type.
func isConversionBefore(rec audit.Record, s *audit.Subject) bool {
	return rec.Op == audit.OpConvertEntity && s == rec.Before && rec.After != nil && rec.After.ID == s.ID
}

// otherIDs returns the ids rec names besides id, leaving out the earlier id
// of a rename or conversion into id: that is id's own earlier name, not
// another entity. The later id of a rename away from id is kept, so it is
// checked like any other: the entity may now be hidden under its new id.
func otherIDs(rec audit.Record, id string) []string {
	var out []string
	for _, s := range []*audit.Subject{rec.Subject, rec.Before, rec.After} {
		if s == nil || isLineage(rec, s, id) {
			continue
		}
		for _, other := range []string{s.ID, s.FromID, s.ToID} {
			if other != "" && other != id {
				out = append(out, other)
			}
		}
	}
	return out
}

// isLineage reports whether s is the Before of a rename or conversion into
// id.
func isLineage(rec audit.Record, s *audit.Subject, id string) bool {
	if rec.Op != audit.OpRenameEntity && rec.Op != audit.OpConvertEntity {
		return false
	}
	return s == rec.Before && rec.After != nil && rec.After.ID == id
}

// changeRecord builds the reader's view of e and the properties it names,
// or reports false when the reader may not see it at all: a renumber of
// siblings, or an update of properties all hidden or managed. The
// presentation then leaves out a system actor's record or an update of
// hidden properties only. An update that also changed the body is kept for
// that: the body is served with the entity.
func changeRecord(
	ctx context.Context, gate nameGate, e audit.Entry, present ChangesPresentation,
) (ChangeRecord, []string, bool) {
	r := e.Record
	if strings.HasPrefix(r.TriggeredBy, renumberTrigger) {
		return ChangeRecord{}, nil, false
	}
	if present.HideSystem && SystemActor(r.Principal.User) {
		return ChangeRecord{}, nil, false
	}
	summary := ChangeSummary(r.Summary)
	content := strings.HasPrefix(r.Summary, mentionRewritePrefix)
	var names []string
	if upd, found := parseUpdate(r.Summary); found {
		content = upd.content
		var ok bool
		if names, ok = gate.visible(ctx, r.Subject, upd); !ok && !content {
			return ChangeRecord{}, nil, false
		}
		summary = "updated"
		if len(names) > 0 {
			summary = updatedPrefix + strings.Join(names, ",")
		}
	}
	if summary == "" && (r.Op == audit.OpUpdateEntity || r.Op == audit.OpUpdateRelation) {
		// An update summary of an unknown shape still says what happened.
		summary = "updated"
	}
	return ChangeRecord{
		Seq:     e.Seq,
		Time:    r.Time,
		Op:      r.Op,
		Subject: copySubject(r.Subject),
		Before:  copySubject(r.Before),
		After:   copySubject(r.After),
		User:    r.Principal.User,
		Tool:    r.Principal.Tool,
		Summary: summary,
		Trigger: TriggerKind(r.TriggeredBy),

		ContentChanged: content && r.Op == audit.OpUpdateEntity,
	}, names, true
}

func copySubject(s *audit.Subject) *audit.Subject {
	if s == nil {
		return nil
	}
	return &audit.Subject{
		Kind: s.Kind, Type: s.Type, ID: s.ID, Face: s.Face,
		RelationType: s.RelationType, FromID: s.FromID, FromFace: s.FromFace, ToID: s.ToID,
	}
}

const (
	// updatedPrefix starts the summary of an update that lists its properties.
	updatedPrefix = "updated: "
	// contentSuffix ends the summary of an update that changed the body
	// (entitymanager's contentChanged).
	contentSuffix = "; content"
	// mentionRewritePrefix starts the summary of a body edit a rename made
	// (entitymanager's recordMentionRewriteAudit). The rest names entities.
	mentionRewritePrefix = "rewrote mentions of "
)

// name is a configuration name: a property, type, face, conversion or
// automation name. An entity id would also match, so a summary shape below
// puts a name only where the write path puts a configuration name.
const name = `[A-Za-z0-9_.-]+`

// summaryShapes are the summaries a change list keeps. Each names only
// configuration; one that may name an entity (a copy's source and target, a
// mention rewrite's ids) or count hidden rows (a cascade's relation count) is
// not here or has the count cut first.
var summaryShapes = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`(?:created|deleted|restored|renamed|updated)(?: \(undoable\))?(?: face ` + name + `)?`,
	`(?:renumbered|moved) ` + name,
	`(?:created|removed) by conversion to ` + name,
	`converted from ` + name + ` by ` + name + `(?: face ` + name + `)?`,
	`purged after soft delete`,
}, "|") + `)$`)

// countSuffix is the relation count a delete or purge summary ends with.
var countSuffix = regexp.MustCompile(` \((?:cascade: )?\d+ relations\)$`)

// ChangeSummary returns summary when it has a shape that names no entity,
// with any relation count cut, and "" otherwise. The summary of an update that
// says what changed is not one of them: its properties are judged one by one.
func ChangeSummary(summary string) string {
	s := countSuffix.ReplaceAllString(summary, "")
	if summaryShapes.MatchString(s) {
		return s
	}
	return ""
}

// namedTriggers are the trigger kinds whose label after the colon is a
// configuration name, kept whole.
var namedTriggers = map[string]bool{"automation": true, "schedule": true, "renumber": true}

// renumberTrigger starts the triggered_by label of a sibling a move
// renumbered (entitymanager's auditRenumbered).
const renumberTrigger = "renumber:"

// TriggerKind returns the kind of a triggered_by label: the part before the
// first colon, or the whole label for an automation, schedule or renumber,
// whose rest is a configuration name. Other kinds carry entity ids
// (cascade:delete-entity:<id>, rename:<old>-><new>), which a change list
// does not gate.
func TriggerKind(label string) string {
	kind, rest, found := strings.Cut(label, ":")
	if !found {
		return label
	}
	if namedTriggers[kind] && !strings.Contains(rest, ":") {
		return label
	}
	return kind
}
