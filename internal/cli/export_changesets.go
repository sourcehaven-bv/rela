package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// changesetReader is the part of the proposal store the export reads.
type changesetReader interface {
	List(ctx context.Context, f proposals.Filter, pg proposals.Page, now time.Time) ([]proposals.Summary, string, error)
	Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error)
}

// ExportChangeset is one stored changeset in `rela export --all`. It leaves
// out what never leaves the server: the proposer's keys, the version hashes,
// the claims and the reviewers' conflict choices, which carry a version.
type ExportChangeset struct {
	ID      string              `json:"id" yaml:"id"`
	User    string              `json:"user,omitempty" yaml:"user,omitempty"`
	Tool    string              `json:"tool,omitempty" yaml:"tool,omitempty"`
	Source  string              `json:"source" yaml:"source"`
	Model   string              `json:"model,omitempty" yaml:"model,omitempty"`
	Note    string              `json:"note,omitempty" yaml:"note,omitempty"`
	Status  string              `json:"status" yaml:"status"`
	Created time.Time           `json:"created" yaml:"created"`
	Updated time.Time           `json:"updated" yaml:"updated"`
	Expires time.Time           `json:"expires" yaml:"expires"`
	Ops     []ExportChangesetOp `json:"ops" yaml:"ops"`
}

// ExportChangesetOp is one op of an [ExportChangeset].
type ExportChangesetOp struct {
	Seq       int                   `json:"seq" yaml:"seq"`
	Kind      string                `json:"kind" yaml:"kind"`
	Target    string                `json:"target,omitempty" yaml:"target,omitempty"`
	Type      string                `json:"type,omitempty" yaml:"type,omitempty"`
	Values    []ExportChangeValue   `json:"values,omitempty" yaml:"values,omitempty"`
	Body      *proposals.Text       `json:"body,omitempty" yaml:"body,omitempty"`
	Relation  *ExportChangeRelation `json:"relation,omitempty" yaml:"relation,omitempty"`
	Warnings  []proposals.Warning   `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	State     string                `json:"state" yaml:"state"`
	Erased    bool                  `json:"erased,omitempty" yaml:"erased,omitempty"`
	DecidedBy string                `json:"decided_by,omitempty" yaml:"decided_by,omitempty"`
	Decided   *time.Time            `json:"decided,omitempty" yaml:"decided,omitempty"`
	EditedBy  string                `json:"edited_by,omitempty" yaml:"edited_by,omitempty"`
	Edited    *time.Time            `json:"edited,omitempty" yaml:"edited,omitempty"`
}

// ExportChangeValue is one property of an op: the value the proposer saw and
// the one it proposed.
type ExportChangeValue struct {
	Property string `json:"property" yaml:"property"`
	Base     any    `json:"base,omitempty" yaml:"base,omitempty"`
	Proposed any    `json:"proposed,omitempty" yaml:"proposed,omitempty"`
	Unset    bool   `json:"unset,omitempty" yaml:"unset,omitempty"`
}

// ExportChangeRelation is the relation of a relate or unrelate op.
type ExportChangeRelation struct {
	Type   string              `json:"type" yaml:"type"`
	From   string              `json:"from,omitempty" yaml:"from,omitempty"`
	To     string              `json:"to,omitempty" yaml:"to,omitempty"`
	Values []ExportChangeValue `json:"values,omitempty" yaml:"values,omitempty"`
}

// allChangesets reads every stored changeset from the raw proposal store,
// as allRecords reads the record store, ordered by id. A changeset that goes
// between the list and its read is left out.
func allChangesets(ctx context.Context, svc *readServices) ([]ExportChangeset, error) {
	if svc.Changesets == nil {
		return nil, nil
	}
	now := time.Now()
	var out []ExportChangeset
	after := ""
	for {
		page, next, err := svc.Changesets.List(ctx, proposals.Filter{},
			proposals.Page{After: after, Limit: proposals.MaxPage}, now)
		if err != nil {
			return nil, fmt.Errorf("export changesets: %w", err)
		}
		for _, sum := range page {
			cs, err := svc.Changesets.Get(ctx, sum.ID, now)
			if errors.Is(err, proposals.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("export changeset %s: %w", sum.ID, err)
			}
			exp, err := changesetToExport(cs)
			if err != nil {
				return nil, fmt.Errorf("export changeset %s: %w", sum.ID, err)
			}
			out = append(out, exp)
		}
		if next == "" {
			break
		}
		after = next
	}
	slices.SortFunc(out, func(a, b ExportChangeset) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func changesetToExport(cs proposals.Changeset) (ExportChangeset, error) {
	out := ExportChangeset{
		ID: cs.ID, User: cs.Proposer.User, Tool: cs.Proposer.Tool, Source: cs.Source, Model: cs.Model,
		Note: cs.Note, Status: string(cs.Status), Created: cs.Created, Updated: cs.Updated, Expires: cs.Expires,
		Ops: make([]ExportChangesetOp, len(cs.Ops)),
	}
	for i, op := range cs.Ops {
		exp, err := opToExport(op)
		if err != nil {
			return ExportChangeset{}, err
		}
		out.Ops[i] = exp
	}
	return out, nil
}

func opToExport(op proposals.Op) (ExportChangesetOp, error) {
	values, err := valuesToExport(op.Values)
	if err != nil {
		return ExportChangesetOp{}, err
	}
	out := ExportChangesetOp{
		Seq: op.Seq, Kind: string(op.Kind), Type: op.Type, Values: values, Body: op.Body,
		Warnings: op.Warnings, State: string(op.State), Erased: op.Erased, DecidedBy: op.DecidedBy,
		Decided: timeOrNil(op.Decided), EditedBy: op.EditedBy, Edited: timeOrNil(op.Edited),
	}
	if op.Target.ID != "" {
		out.Target = op.Target.String()
	}
	if r := op.Relation; r != nil {
		rv, err := valuesToExport(r.Values)
		if err != nil {
			return ExportChangesetOp{}, err
		}
		out.Relation = &ExportChangeRelation{Type: r.Type, To: r.To, Values: rv}
		if r.From.ID != "" {
			out.Relation.From = r.From.String()
		}
	}
	return out, nil
}

func valuesToExport(vs []proposals.Value) ([]ExportChangeValue, error) {
	if len(vs) == 0 {
		return nil, nil
	}
	out := make([]ExportChangeValue, len(vs))
	for i, v := range vs {
		out[i] = ExportChangeValue{Property: v.Property, Unset: v.Unset}
		if err := decodeValue(v.Base, &out[i].Base); err != nil {
			return nil, err
		}
		if err := decodeValue(v.Proposed, &out[i].Proposed); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// decodeValue decodes a stored value into v. An absent value leaves v nil.
func decodeValue(raw json.RawMessage, v *any) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("value: %w", err)
	}
	return nil
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
