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
// not used: the Go path cuts the search at the free-text relevance cap
// before it narrows to that type, so a filter on another type changes which
// rows of this type are kept. Free text needs no gate: the searcher matches
// only the fields the reader sees (BUG-IPO4UH). A grouped search redacts the
// values it folds instead of refusing them, unlike a grouped list.
//
// Dashboard `query:` cards reach `/_search` through the SPA too, so they are
// gated like a caller's query; the operator is warned at load
// (configuredFieldUses). Next-action `query:` sources stay outside the gate:
// they are operator config that the reader cannot change, like a list's
// `condition:` (listfieldgate.go).

// gatedSearchQuery is a caller's search query after gateSearchQuery checked
// every property it filters or sorts on. searchPage, searchPosition,
// searchGroups and the search scope of resolveScope take it.
// TestGatedSearchQuery_BuiltOnlyByTheGate keeps the literal in this file;
// TestExecuteQueryCallers pins the callers of the raw-string readers below.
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
	uses := searchQueryProperties(sq)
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

// gateScope is the gated query of a search scope, and the zero value for any
// other scope, which carries no search query.
func (h *entityReadHandler) gateScope(ctx context.Context, scope ScopeDescriptor) (gatedSearchQuery, error) {
	if scope.Source != "search" {
		return gatedSearchQuery{}, nil
	}
	return gateSearchQuery(ctx, h.fields(), h.schema().Meta, scope.Q)
}

// searchQueryProperties is every property sq filters or sorts on; virtual
// sort keys name no property and are left out.
func searchQueryProperties(sq *searchparser.SearchQuery) []listQueryProperty {
	var uses []listQueryProperty
	for _, f := range sq.PropertyFilters {
		uses = append(uses, listQueryProperty{property: f.Property, use: "filter"})
	}
	for _, s := range sq.SortClauses {
		if !filter.IsVirtualSortProperty(s.Property) {
			uses = append(uses, listQueryProperty{property: s.Property, use: "sort"})
		}
	}
	return uses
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
	var uses []configuredFieldUse
	if cfg.Dashboard != nil {
		uses = append(uses, cardQueryFieldUses("default dashboard", *cfg.Dashboard, meta)...)
	}
	for name, dash := range cfg.Dashboards {
		uses = append(uses, cardQueryFieldUses(fmt.Sprintf("dashboard %q", name), dash, meta)...)
	}
	return uses
}

// cardQueryFieldUses is dashboardQueryFieldUses for one dashboard, named by
// label in the warning.
func cardQueryFieldUses(
	label string, dash dataentryconfig.DashboardConfig, meta *metamodel.Metamodel,
) []configuredFieldUse {
	var uses []configuredFieldUse
	for i, card := range dash.Cards {
		if card.Query == "" {
			continue
		}
		surface := fmt.Sprintf("%s card %d (%q)", label, i, card.Title)
		sq := searchparser.ParseQuery(card.Query)
		for _, typ := range searchGateTypes(meta, sq.EntityTypes) {
			for _, u := range searchQueryProperties(sq) {
				uses = append(uses, configuredFieldUse{surface: surface, entityType: typ, property: u.property})
			}
		}
	}
	return uses
}
