package storeutil

import (
	"regexp"
	"strings"
)

// Shared SQL text helpers for the point-in-time read seams of the database
// backends (TKT-6KLUT3U). Each backend prefixes its read statements with CTEs
// named after the live tables; these helpers do the text work.

// writeStatement matches a statement that modifies data: one that opens with
// a write keyword, one whose main statement follows a WITH list, and one with
// a data-modifying CTE (`WITH g AS (DELETE ... RETURNING *) SELECT ...`).
var writeStatement = regexp.MustCompile(
	`(?is)^\s*(insert|update|delete|replace|merge|truncate|copy|lock)\b` +
		`|\)\s*(insert|update|delete|replace|merge)\s` +
		`|\bas\s+(not\s+)?(materialized\s+)?\(\s*(insert|update|delete|merge)\b`)

// IsWriteStatement reports whether sql modifies data, by the shapes
// writeStatement names. It is a backstop behind a seam that already refuses
// its write entry points, not a parser: it does not see a write inside a
// function the statement calls, nor a locking read (SELECT ... FOR UPDATE).
func IsWriteStatement(sql string) bool { return writeStatement.MatchString(sql) }

// leadingWith matches a statement's own WITH list.
var leadingWith = regexp.MustCompile(`(?is)^\s*with(\s+recursive)?\s`)

// PrefixCTEs puts ctes (a comma-separated CTE list) in front of sql. A
// statement that opens with WITH or WITH RECURSIVE keeps its keyword, and its
// own CTEs follow the ones added.
func PrefixCTEs(sql, ctes string) string {
	m := leadingWith.FindStringSubmatchIndex(sql)
	if m == nil {
		return "WITH " + ctes + "\n" + sql
	}
	keyword := "WITH "
	if m[2] >= 0 {
		keyword = "WITH RECURSIVE "
	}
	return keyword + ctes + ",\n" + sql[m[1]:]
}

// liveMarker prefixes a table name in read SQL that must name the live table
// even under a read instant. Outside an instant it is a comment, so the name
// resolves to the live table as written. Under one the seam replaces it with
// a schema qualifier ([ResolveLive]), which no snapshot CTE can shadow.
const liveMarker = "/*rela:live*/"

// LiveTable renders table so that it reads the live rows under a read
// instant too. The ACL read gate uses it: history is read with today's ACL.
func LiveTable(table string) string { return liveMarker + table }

// liveRowMarker prefixes the alias of a candidate row whose properties must
// be today's even under a read instant.
const liveRowMarker = "/*rela:live-row*/"

// liveRowProperties matches the properties column of a [LiveRow] alias.
var liveRowProperties = regexp.MustCompile(regexp.QuoteMeta(liveRowMarker) + `(\w+)\.properties\b`)

// LiveRow renders alias, a row of `entities`, so that its properties column
// reads the live row under a read instant. Without an instant it is the
// column as written, so an index on it still serves. Only `.properties` may
// be read through it. The column is NULL when the row no longer exists, or
// when it took the id after the alias row was written: it then belongs to
// another entity, whose values say nothing about the alias row.
func LiveRow(alias string) string { return liveRowMarker + alias }

// liveRowQuery reads the live properties of the candidate row aliased ${1}.
const liveRowQuery = `(SELECT live_row.properties FROM {S}.entities live_row` +
	` WHERE live_row.id = ${1}.id AND live_row.face = ${1}.face AND live_row.type = ${1}.type` +
	` AND live_row.id_since <= ${1}.updated_at)`

// sameEntityMarker ends a TRUE that a read instant turns into the check that
// the candidate row's entity still holds its id.
const sameEntityMarker = "/*rela:same-entity*/"

// sameEntityCond matches a [SameEntity] condition.
var sameEntityCond = regexp.MustCompile(`\(TRUE/\*rela:row (\w+)\*/` + regexp.QuoteMeta(sameEntityMarker) + `\)`)

// SameEntity renders the condition that alias, a row of `entities`, belongs
// to the entity that holds its id today. A gate that reads today's edges of
// the id needs it: under a read instant the edges of another entity with the
// same id say nothing about the row. It is TRUE without an instant. The proof
// is a live row that has held the id since before the alias row was written
// (`id_since`, set by an insert and by a rename). It is compared with that
// write and not with the instant, which may lie between the two entities.
func SameEntity(alias string) string {
	return "(TRUE/*rela:row " + alias + "*/" + sameEntityMarker + ")"
}

// sameEntityQuery is [SameEntity] for the row aliased ${1} under an instant.
const sameEntityQuery = `EXISTS (SELECT 1 FROM {S}.entities held WHERE held.id = ${1}.id` +
	` AND held.type = ${1}.type AND held.id_since <= ${1}.updated_at)`

// ResolveLive qualifies every [LiveTable] name in sql with qualifier (an
// already quoted schema name), so it bypasses the snapshot CTEs, and reads
// every [LiveRow] property from the qualified live table. It turns every
// [SameEntity] into its check.
func ResolveLive(sql, qualifier string) string {
	r := strings.NewReplacer("{S}", strings.ReplaceAll(qualifier, "$", "$$"))
	sql = sameEntityCond.ReplaceAllString(sql, r.Replace(sameEntityQuery))
	sql = liveRowProperties.ReplaceAllString(sql, r.Replace(liveRowQuery))
	return strings.ReplaceAll(sql, liveMarker, qualifier+".")
}
