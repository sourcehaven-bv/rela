package aclaudit

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
)

// RowGrantProperties returns, per entity type, the properties a `when:` on a
// `read:`, `update:` or `delete:` entry reads (TKT-3X3P163). Both are
// sorted. p must have compiled conditions ([acl.CompileRowConditions]); an
// entry without one is skipped.
func RowGrantProperties(p *acl.Policy) map[string][]string {
	out := map[string][]string{}
	for _, role := range p.Roles {
		for _, g := range role.Rows {
			if g.Condition == nil {
				continue
			}
			for _, term := range g.Condition.Terms {
				if typ := g.Type(); !slices.Contains(out[typ], term.Property) {
					out[typ] = append(out[typ], term.Property)
				}
			}
		}
	}
	for _, props := range out {
		slices.Sort(props)
	}
	return out
}

// checkRowGrantPropertyWritable is A19, a fact and not a problem: a role can
// change a property that a conditional grant reads, so it can move a row into
// or out of another role's reach. A grant under a `when:` counts
// too: the role can still do so on the rows its condition holds for. A role
// whose `fields:` block leaves the property out is not reported.
func checkRowGrantPropertyWritable(p *acl.Policy) []Finding {
	var f []Finding
	gating := RowGrantProperties(p)
	for _, typ := range slices.Sorted(maps.Keys(gating)) {
		for _, name := range sortedRoleNames(p) {
			role := p.Roles[name].Widest()
			if !slices.ContainsFunc(role.Update, func(e string) bool { return acl.GrantKeyApplies(e, typ) }) {
				continue
			}
			for _, prop := range gating[typ] {
				if !mayWrite(role, typ, prop) {
					continue
				}
				f = append(f, Finding{
					Rule: "A19-row-grant-property-writable", Severity: Info, Subject: name,
					Detail: fmt.Sprintf("role %q can change %q on %q, and a `when:` on that property decides "+
						"who may read or change the row. The condition is judged on the row as stored, so "+
						"this role can change who has access.", name, prop, typ),
					Fix: fmt.Sprintf("If that is not intended, give the role a `fields:` block for %q that "+
						"leaves %q out. The `rela` CLI and stdio MCP do not check `fields:`.", typ, prop),
				})
			}
		}
	}
	return f
}

// mayWrite reports whether role's `fields:` blocks let it write prop on some
// face of typ, under a condition or not.
func mayWrite(role acl.RoleDef, typ, prop string) bool {
	declared := false
	for key, grants := range role.Fields {
		if !acl.GrantKeyApplies(key, typ) {
			continue
		}
		declared = true
		if slices.ContainsFunc(grants, func(g acl.FieldGrant) bool { return g.Field == prop }) {
			return true
		}
	}
	return !declared
}

// UnsetRowGrantProperty is A20: rows rows of typ have no value for prop,
// which a conditional grant compares. No such grant covers those rows.
func UnsetRowGrantProperty(typ, prop string, rows int) Finding {
	return Finding{
		Rule: "A20-row-grant-property-unset", Severity: Low, Subject: typ,
		Detail: fmt.Sprintf("%d row(s) of %q have no value for %q. A `when:` in acl.yaml compares that "+
			"property, and an empty value matches no condition, so that entry does not cover those rows. "+
			"A schema default does not count.", rows, typ, prop),
		Fix: fmt.Sprintf("Set %q on these rows, for example with a data migration.", prop),
	}
}
