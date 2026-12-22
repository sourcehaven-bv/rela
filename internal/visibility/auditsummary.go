package visibility

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// hookPrefix starts the part of an update summary that names the save hook.
const hookPrefix = "; hook:"

// nameList is a joined list of property names, escaped by entitymanager's
// joinNames.
const nameList = `(?:[^;\\]|\\[,;\\])+`

// updateShape is the summary of an update that says what changed: the caller's
// properties, the body, and the save hook with the properties it changed. A
// hook is a Lua file; a summary whose hook name holds a colon is not read.
var updateShape = regexp.MustCompile(
	`^updated(?:: (` + nameList + `))?(` + contentSuffix + `)?(?:` + hookPrefix + `[^:]*\.lua: (` + nameList + `))?$`)

// contentMark finds the body change in an update summary that updateShape
// does not match.
var contentMark = regexp.MustCompile(`[^\\]` + contentSuffix + `(?:` + hookPrefix + `.*)?$`)

// nameParts is one list of property names of a summary. The last name of an
// open list may be cut.
type nameParts struct {
	names []string
	open  bool
}

// updateSummary is what the summary of an update says changed: the properties
// the caller changed, those the save hook changed, and whether the body did.
type updateSummary struct {
	lists   [2]nameParts
	content bool
}

// parseUpdate reads the summary of an update that says what changed, and
// reports false for any other. One that cannot be read names no property. A
// summary of [audit.FieldLimit] characters is read as a cut one.
func parseUpdate(summary string) (updateSummary, bool) {
	if !strings.HasPrefix(summary, updatedPrefix) && !strings.HasPrefix(summary, "updated; ") {
		return updateSummary{}, false
	}
	content := contentMark.MatchString(summary)
	cut := utf8.RuneCountInString(summary) >= audit.FieldLimit
	if cut {
		summary = trimHalfEscape(summary)
	}
	m := updateShape.FindStringSubmatch(summary)
	if m == nil && cut {
		summary, cut = trimHalfMarker(summary)
		m = updateShape.FindStringSubmatch(summary)
	}
	if m == nil {
		return updateSummary{content: content}, true
	}
	u := updateSummary{content: m[2] != ""}
	u.lists[0] = nameParts{names: splitNames(m[1]), open: cut && m[2] == "" && m[3] == ""}
	u.lists[1] = nameParts{names: splitNames(m[3]), open: cut}
	return u, true
}

// trimHalfEscape removes a backslash whose escaped character was cut off.
func trimHalfEscape(s string) string {
	if n := len(s) - len(strings.TrimRight(s, `\`)); n%2 == 1 {
		return s[:len(s)-1]
	}
	return s
}

// trimHalfMarker removes the unfinished last part of a cut summary. It
// reports whether the last name before that part may still be cut: only a
// complete [hookPrefix] says that it is not.
func trimHalfMarker(s string) (string, bool) {
	if before, _, ok := strings.CutLast(s, hookPrefix); ok {
		return before, false
	}
	i := strings.LastIndex(s, ";")
	if i >= 0 && (strings.HasPrefix(contentSuffix, s[i:]) || strings.HasPrefix(hookPrefix, s[i:])) {
		return s[:i], true
	}
	return s, true
}

// splitNames splits a joined list of property names and removes the escapes.
// It keeps empty entries.
func splitNames(list string) []string {
	if list == "" {
		return nil
	}
	var names []string
	var name strings.Builder
	escaped := false
	for _, r := range list {
		switch {
		case !escaped && r == '\\':
			escaped = true
			continue
		case !escaped && r == ',':
			names = append(names, name.String())
			name.Reset()
		default:
			name.WriteRune(r)
		}
		escaped = false
	}
	return append(names, name.String())
}

// nameGate decides which property names of an update summary a reader gets.
type nameGate struct {
	fields FieldVisibility
	// hide are the names the presentation leaves out.
	hide []string
	// joined are the declared names with a comma that the reader does not see
	// on every row, split at the commas.
	joined [][]string
}

func newNameGate(ctx context.Context, fields FieldVisibility, q ChangesQuery) nameGate {
	g := nameGate{fields: fields, hide: q.Present.HideProperties}
	for _, p := range q.Properties {
		if strings.Contains(p, ",") && !fields.FieldVisibleOnEveryRow(ctx, q.Type, p) {
			g.joined = append(g.joined, strings.Split(p, ","))
		}
	}
	return g
}

// visible returns the properties of upd that the principal sees on
// every row of the subject's type, that rela does not manage and that the
// presentation does not hide, sorted. It reports false when that leaves none:
// the record then tells only when a value the reader may not see changed, or
// only a hidden property changed. A relation's properties are never named:
// their visibility is judged per relation, which this list does not do, so a
// relation update names none.
func (g nameGate) visible(ctx context.Context, subject *audit.Subject, upd updateSummary) ([]string, bool) {
	if subject == nil || !subject.IsEntity() {
		return nil, true
	}
	var shown []string
	for _, list := range upd.lists {
		skip := g.skipped(list)
		for i, p := range list.names {
			whole := !skip[i] && p != "" && p != audit.MoreNames && strings.TrimSpace(p) == p
			if !whole || entity.IsManagedName(p) || slices.Contains(g.hide, p) {
				continue
			}
			if g.fields.FieldVisibleOnEveryRow(ctx, subject.Type, p) {
				shown = append(shown, p)
			}
		}
	}
	slices.Sort(shown)
	shown = slices.Compact(shown)
	return shown, len(shown) > 0
}

// skipped marks the entries of list that are no whole name: the last one of an
// open list, and those that belong to a name in g.joined.
func (g nameGate) skipped(list nameParts) []bool {
	skip := make([]bool, len(list.names))
	if list.open && len(skip) > 0 {
		skip[len(skip)-1] = true
	}
	for _, name := range g.joined {
		end := 0
		for i := range list.names {
			n := matchParts(list.names[i:], name, list.open)
			for k := max(i, end); k < i+n; k++ {
				skip[k] = true
			}
			end = max(end, i+n)
		}
	}
	return skip
}

// matchParts returns how many entries at the start of list belong to name, or
// 0. In an open list, name may go on past the end of the list.
func matchParts(list, name []string, open bool) int {
	for k, part := range name {
		switch {
		case k == len(list):
			return 0
		case open && k == len(list)-1 && strings.HasPrefix(part, list[k]):
			return k + 1
		case list[k] != part:
			return 0
		}
	}
	return len(name)
}
