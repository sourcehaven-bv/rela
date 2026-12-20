package httpapi

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/filter"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/search/searchparser"
)

// Search filter and sort field gate (BUG-BINAR2).
//
// A `/_search` query or a `_position` search scope may carry property terms
// (`status:x`, `prop:p<v`) and `sort:` keys. They are evaluated on raw values
// before the served rows are redacted, so on a property `visible:` hides they
// would confirm a value, bisect it or order rows by it. The gate refuses such
// a query with 400 property_not_visible, by the rule the list gate applies to
// `filter[]` and `sort` (see listfieldgate.go).
//
// The gate checks every type the terms can reach: the query's `type:` tokens,
// or every declared type when there are none. A `_position` scope's `type` is
// not used, because the Go path evaluates the query on every type before it
// narrows the result. Free text needs no gate: the searcher matches only the
// fields the reader sees (BUG-IPO4UH). A grouped search redacts the values it
// folds and needs none either.
//
// Dashboard `query:` cards reach `/_search` through the SPA too, so they are
// gated like a caller's query; the operator is warned at load
// (configuredFieldUses).

// gatedSearchQuery is a caller's search query after gateSearchQuery checked
// every property it filters or sorts on. searchPage, searchPosition and the
// search scope of resolveScope take it, so no caller edge reaches them with
// an unchecked query. TestGatedSearchQuery_BuiltOnlyByTheGate keeps the
// literal in this file.
type gatedSearchQuery struct {
	text string
}

// searchFieldVisibility is what gateSearchQuery needs from the field verdict
// resolver: the live rule, and the rule for an as-of read.
type searchFieldVisibility interface {
	fieldVisibility
	FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool
}

// gateSearchQuery checks every property term and sort key of query against
// fields on each type the query can reach, and returns the checked query or
// an errPropertyNotVisible error naming the first property refused. An as-of
// read is judged by the historical rule, which its redaction uses. The
// answer depends on the policy, the caller's roles and the query text only.
func gateSearchQuery(
	ctx context.Context, fields searchFieldVisibility, meta *metamodel.Metamodel, query string,
) (gatedSearchQuery, error) {
	sq := parseSearchQuery(ctx, query)
	if len(sq.SortClauses) > maxSortKeys {
		return gatedSearchQuery{}, fmt.Errorf("%w: sort names %d properties; at most %d",
			errBadFilter, len(sq.SortClauses), maxSortKeys)
	}
	var uses []listQueryProperty
	for _, f := range sq.PropertyFilters {
		uses = append(uses, listQueryProperty{property: f.Property, use: "filter"})
	}
	for _, s := range sq.SortClauses {
		if !filter.IsVirtualSortProperty(s.Property) {
			uses = append(uses, listQueryProperty{property: s.Property, use: "sort"})
		}
	}
	if len(uses) == 0 {
		return gatedSearchQuery{text: query}, nil
	}
	visible := fields.FieldVisibleOnEveryRow
	if affordances.IsHistoricalSubject(ctx) {
		visible = fields.FieldValueVisibleOnEveryRow
	}
	for _, typ := range searchGateTypes(meta, sq.EntityTypes) {
		for _, u := range uses {
			if !visible(ctx, typ, u.property) {
				return gatedSearchQuery{}, &propertyNotVisibleError{use: u.use, property: u.property, entityType: typ}
			}
		}
	}
	return gatedSearchQuery{text: query}, nil
}

// searchGateTypes is the sorted set of canonical type names the `type:`
// tokens name, or every declared type when there are none. An alias is
// resolved, so the gate judges the type a reader would read.
func searchGateTypes(meta *metamodel.Metamodel, named []string) []string {
	if len(named) == 0 {
		return slices.Sorted(maps.Keys(meta.Entities))
	}
	out := make([]string, 0, len(named))
	for _, t := range named {
		out = append(out, meta.ResolveAlias(t))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// dashboardQueryFieldUses returns the properties each dashboard `query:`
// card filters or sorts on, per type its query reaches. The SPA runs the
// card through `/_search`, so gateSearchQuery refuses it for a reader who
// does not see such a property on every row.
func dashboardQueryFieldUses(cfg *Config, meta *metamodel.Metamodel) []configuredFieldUse {
	dashboards := map[string]dataentryconfig.DashboardConfig{}
	if cfg.Dashboard != nil {
		dashboards[""] = *cfg.Dashboard
	}
	maps.Copy(dashboards, cfg.Dashboards)
	var uses []configuredFieldUse
	for name, dash := range dashboards {
		for i, card := range dash.Cards {
			if card.Query == "" {
				continue
			}
			surface := fmt.Sprintf("dashboard %q card %d (%q)", name, i, card.Title)
			sq := searchparser.ParseQuery(card.Query)
			var props []string
			for _, f := range sq.PropertyFilters {
				props = append(props, f.Property)
			}
			for _, s := range sq.SortClauses {
				if !filter.IsVirtualSortProperty(s.Property) {
					props = append(props, s.Property)
				}
			}
			for _, typ := range searchGateTypes(meta, sq.EntityTypes) {
				for _, p := range props {
					uses = append(uses, configuredFieldUse{surface: surface, entityType: typ, property: p})
				}
			}
		}
	}
	return uses
}
