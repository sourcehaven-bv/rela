package pgstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// unsafeDDLNameChar mirrors metamodel.unsafeSchemaNameChar. It is duplicated
// here (rather than importing metamodel — an arch-lint boundary the store layer
// must not cross) as pure defense-in-depth: the metamodel already rejects these
// names at load, and quoteLiteral escapes safely, but the reconciler must never
// interpolate a name carrying a quote, backslash, or control character into DDL
// even if it somehow arrives unvalidated.
var unsafeDDLNameChar = regexp.MustCompile(`['\\\x00-\x1f\x7f]`)

// safeDDLName reports whether name is safe to interpolate into reconciler DDL.
func safeDDLName(name string) bool {
	return name != "" &&
		!unsafeDDLNameChar.MatchString(name) &&
		strings.TrimSpace(name) == name
}

// Derived-schema reconciliation (TKT-3Q0GP1). pgstore implements the optional
// [store.DerivedSchemaReconciler] capability: it synthesizes Postgres objects
// from validated project configuration. `unique: true` becomes a partial
// unique expression index; eligible static query shapes become partial
// composite expression indexes over their scalar string properties.
//
// Reconciliation is STATELESS: the metamodel is the desired set, the live
// catalog (pg_indexes) is the actual set, and a name prefix marks ownership.
// See the package/interface docs on store.DerivedSchemaReconciler.

// ErrReconcileBusy is returned by Reconcile when another process already holds
// the reconcile advisory lock for this schema. It is not a failure: reconcile is
// idempotent and the holder is converging the same schema to the same desired
// state, so the caller can safely treat it as "nothing to do this pass".
var ErrReconcileBusy = errors.New("pgstore: reconcile already in progress for this schema")

// reconcileAdvisoryLockKey serializes concurrent reconcilers OF THIS SCHEMA,
// analogous to migrateAdvisoryLockKey. "RELD" (derived). Distinct from the
// migrate/write/sweep keys so a reconcile never blocks (or is blocked by) an
// unrelated DDL/write path spuriously.
const reconcileAdvisoryLockKey = 0x52_45_4c_44 // "RELD"

// derivedUniquePrefix is the name namespace the `unique` rule OWNS. The
// reconciler only ever drops indexes under this exact prefix, so a future rule
// (e.g. an enum CHECK under a different prefix) cannot be clobbered by this one.
// It is also the discriminator the write path matches on (see mapUniqueViolation).
const derivedUniquePrefix = "rela_derived_uniq__"

// derivedQueryPrefix is owned exclusively by the static-query index rule.
const derivedQueryPrefix = "rela_derived_query__"

const derivedListPrefix = "rela_derived_list__"

// derivedEmptyPrefix is owned exclusively by the empty-value index rule.
const derivedEmptyPrefix = "rela_derived_empty__"

// derivedIndexShape is hashed into every derived index name. Changing an
// index's column layout must change its name, or the reconciler keeps the
// old index under the name it still computes. "face-key" is TKT-7IZHP0 A9:
// face became a key column instead of a partial guard on the implicit face.
const derivedIndexShape = "face-key"

// uniqueIndexName is the deterministic index name for a (type, property) unique
// rule. Deterministic across processes and versions (no per-run entropy) so the
// drop side of reconcile is safe: an index whose name is not recomputed from the
// current metamodel is, by definition, no longer desired. A NUL separator makes
// the (type, property) encoding unambiguous so ("ab","c") and ("a","bc") cannot
// collide. The SHA-256 hex is truncated to keep the whole name within Postgres's
// 63-byte identifier limit (prefix 19 + 32 hex = 51 bytes).
//
// uniqueIndexShape participates in the hash so that CHANGING the index
// definition renames it. The DDL is `CREATE UNIQUE INDEX IF NOT EXISTS`, so a
// deployment carrying the previous definition under the previous name would
// silently keep it — and the previous one was scoped `WHERE face = ”`, which
// enforces nothing on a faced type (BUG-HC6I2T). A new name means the
// reconciler creates the correct index and drops the stale one, because a name
// it no longer computes is by definition no longer desired.
func uniqueIndexName(entityType, property string) string {
	sum := sha256.Sum256([]byte(entityType + "\x00" + property + "\x00" + uniqueIndexShape))
	return derivedUniquePrefix + hex.EncodeToString(sum[:16])
}

// uniqueIndexShape versions the unique-index DEFINITION. Bump it whenever the
// DDL below changes in a way that must take effect on an existing deployment.
const uniqueIndexShape = "per-face-v2"

// listIndexName hashes the whole list shape: filters, a separator that no
// property name can contain, then the ordered sort keys — so the same keys
// in a different role or order name a different index.
func listIndexName(spec store.DerivedObjectSpec) string {
	h := sha256.New()
	_, _ = h.Write([]byte(derivedIndexShape))
	_, _ = h.Write([]byte(spec.Type))
	for _, property := range spec.Properties {
		_, _ = h.Write([]byte{'\x00'})
		_, _ = h.Write([]byte(property))
	}
	_, _ = h.Write([]byte{'\x01'})
	for i, property := range spec.OrderBy {
		_, _ = h.Write([]byte{'\x00'})
		_, _ = h.Write([]byte(property))
		// The DECLARED ORDER is part of the index definition, not just the
		// key name: the DDL below ranks by position, so two lists sorting
		// one property under two value orders need two indexes, and
		// reordering `values:` must rebuild rather than keep an index that
		// ranks by the old positions. A name the reconciler no longer
		// computes is dropped, which is what makes that automatic.
		for _, v := range orderValuesAt(spec, i) {
			_, _ = h.Write([]byte{'\x02'})
			_, _ = h.Write([]byte(v))
		}
	}
	return derivedListPrefix + hex.EncodeToString(h.Sum(nil)[:16])
}

// createListIndexDDL is the shape a pushed list page (listpushdown.go)
// scans: type first (a parameter in the query, so it must be a column, not
// a partial-index guard), then face, the equality-filtered properties, the
// sort keys under the collation the page orders by, and id as the
// tiebreak. face is a key column rather than a partial guard
// (TKT-7IZHP0 A9): a page in a world that ranks nothing for the type reads
// one face (see store.FaceSelection.FlattenedWhenUnranked), which may be any face, and
// with face second that page is a range scan.
func createListIndexDDL(name string, spec store.DerivedObjectSpec) string {
	columns := make([]string, 0, 3+len(spec.Properties)+len(spec.OrderBy))
	columns = append(columns, "type", "face")
	for _, property := range spec.Properties {
		columns = append(columns, "(properties->>"+quoteLiteral(property)+")")
	}
	for i, property := range spec.OrderBy {
		if rank := orderRankSQL(property, orderValuesAt(spec, i)); rank != "" {
			columns = append(columns, rank)
		}
		columns = append(columns, "((properties->>"+quoteLiteral(property)+`) COLLATE "C")`)
	}
	columns = append(columns, "id")
	ddl := "CREATE INDEX IF NOT EXISTS " + quoteIdent(name) + " ON entities (" + strings.Join(columns, ", ") + ")"
	// The scalar equality a page pushes carries a jsonb_typeof guard (see
	// propCond). Left out of the index it is a per-row filter the planner
	// cannot estimate, and the misestimate makes a sort look cheaper than
	// walking the index. As the partial predicate it is implied instead.
	guards := make([]string, 0, len(spec.Properties))
	for _, property := range spec.Properties {
		guards = append(guards, "jsonb_typeof(properties->"+quoteLiteral(property)+") = 'string'")
	}
	if len(guards) > 0 {
		ddl += " WHERE " + strings.Join(guards, " AND ")
	}
	return ddl
}

// orderValuesAt returns the declared value order of the i-th sort key, or nil
// when that key compares byte-wise. Tolerates a short or absent OrderValues so
// a caller that only fills OrderBy stays valid.
func orderValuesAt(spec store.DerivedObjectSpec, i int) []string {
	if i >= len(spec.OrderValues) {
		return nil
	}
	return spec.OrderValues[i]
}

// orderRankSQL renders the declared-order rank expression for one key, or ""
// when the key has no declared order.
//
// It must stay CHARACTER-IDENTICAL to the expression orderKeySQL emits in the
// query's ORDER BY, because PostgreSQL matches an expression index by
// expression equivalence. Changing one without the other leaves an index that
// is built, maintained on every write, and never used. Pinned by the EXPLAIN
// test, which runs under a forced generic plan for the same reason.
func orderRankSQL(property string, values []string) string {
	if len(values) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("(CASE (properties->>" + quoteLiteral(property) + ")")
	for i, v := range values {
		sb.WriteString(" WHEN " + quoteLiteral(v) + " THEN " + strconv.Itoa(i))
	}
	sb.WriteString(" ELSE " + strconv.Itoa(len(values)) + " END)")
	return sb.String()
}

// queryIndexShape is hashed into every query index name, on top of
// derivedIndexShape, so a change to the query index layout renames only the
// query indexes. "id-key" is TKT-CKLZMWB: id became the last key column.
const queryIndexShape = "id-key"

func queryIndexName(entityType string, properties []string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(derivedIndexShape))
	_, _ = h.Write([]byte{'\x00'})
	_, _ = h.Write([]byte(queryIndexShape))
	_, _ = h.Write([]byte{'\x00'})
	_, _ = h.Write([]byte(entityType))
	for _, property := range properties {
		_, _ = h.Write([]byte{'\x00'})
		_, _ = h.Write([]byte(property))
	}
	return derivedQueryPrefix + hex.EncodeToString(h.Sum(nil)[:16])
}

// Reconcile implements store.DerivedSchemaReconciler. It converges the derived
// schema for desired and returns one outcome per desired spec plus one per
// discovered orphan. It requires the store handle to be a *pgxpool.Pool (so it
// can hold a session-scoped advisory lock on one connection while issuing each
// DDL statement in its own implicit transaction — a failed CREATE must not
// abort the successful ones). On any other handle it degrades: it returns nil
// outcomes and no error, exactly as a store-open reconcile on an unsupported
// backend would. Returns [ErrReconcileBusy] (non-fatal) if a peer already holds
// the lock.
//
// BOOT-ONLY at present: the wiring layer calls this once at store-open (see
// appbuild.reconcileDerivedSchemaIfSupported). A live metamodel reload does NOT
// re-run it, so a `unique: true` added without a restart is enforced by the
// application scan but not yet by a database index; an operator applies it with
// `rela db reconcile`. (Re-reconciling on reload is a deliberate future
// extension — it needs its own debounce/lock policy for issuing DDL off a file
// watcher.)
func (s derivedSchema) Reconcile(
	ctx context.Context, desired []store.DerivedObjectSpec, opts store.ReconcileOptions,
) ([]store.DerivedObjectOutcome, error) {
	pool, ok := unwrapDB(s.db).(*pgxpool.Pool)
	if !ok {
		return nil, nil
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("pgstore: reconcile: acquire connection: %w", err)
	}
	defer conn.Release()

	// Session-scoped advisory lock: only one process reconciles this schema at a
	// time, so concurrent booting processes cannot race a create against a drop.
	// A dry-run takes it too — it reads the catalog and must see a stable actual
	// set. We use the NON-blocking pg_try_advisory_lock: this runs at store-open
	// on a background context with no deadline, and blocking here would let a
	// peer holding the lock (a long dry-run, or a peer mid-reconcile) stall boot
	// indefinitely — the exact multi-writer contention this feature assumes. If
	// the lock is already held, another process is converging the same schema to
	// the same desired state, so we skip: reconcile is idempotent and the peer's
	// pass covers us. The caller treats a nil/empty result as "nothing to do".
	var locked bool
	if lockErr := conn.QueryRow(ctx,
		`SELECT pg_try_advisory_lock($1::int, hashtext(current_schema()))`,
		reconcileAdvisoryLockKey).Scan(&locked); lockErr != nil {
		return nil, fmt.Errorf("pgstore: reconcile: acquire lock: %w", lockErr)
	}
	if !locked {
		return nil, ErrReconcileBusy
	}
	defer func() {
		_, _ = conn.Exec(ctx,
			`SELECT pg_advisory_unlock($1::int, hashtext(current_schema()))`, reconcileAdvisoryLockKey)
	}()

	// desiredByName maps the deterministic index name -> spec, for the "unique"
	// rule. Skip any spec whose names are unsafe for DDL interpolation — this is
	// defense-in-depth over the metamodel's load-time ValidateSchemaName; a bad
	// name is reported as unenforced rather than silently interpolated.
	desiredByName := make(map[string]store.DerivedObjectSpec, len(desired))
	var outcomes []store.DerivedObjectOutcome
	for _, spec := range desired {
		if spec.Kind != store.DerivedUnique {
			continue // unknown rule kind: not handled by this reconciler yet
		}
		if !safeDDLName(spec.Type) {
			outcomes = append(outcomes, unenforced(spec, "unsafe entity type name for DDL: "+spec.Type))
			continue
		}
		if !safeDDLName(spec.Property) {
			outcomes = append(outcomes, unenforced(spec, "unsafe property name for DDL: "+spec.Property))
			continue
		}
		desiredByName[uniqueIndexName(spec.Type, spec.Property)] = spec
	}

	// actual: this schema's owned unique-rule indexes.
	actual, err := listOwnedUniqueIndexes(ctx, conn)
	if err != nil {
		return nil, fmt.Errorf("pgstore: reconcile: list indexes: %w", err)
	}

	// CREATE missing / report enforced. Deterministic order for stable output.
	for _, name := range sortedNames(desiredByName) {
		spec := desiredByName[name]
		if _, exists := actual[name]; exists {
			outcomes = append(outcomes, store.DerivedObjectOutcome{Spec: spec, State: store.DerivedEnforced})
			continue
		}
		if opts.DryRun {
			// Predict whether a create WOULD succeed by counting current
			// violators, so a dry-run matches the real store-open outcome.
			outcomes = append(outcomes, predictUniqueCreate(ctx, conn, spec, name, opts.ShowValues))
			continue
		}
		outcomes = append(outcomes, createUniqueIndex(ctx, conn, spec, name, opts.ShowValues))
	}

	drops, err := dropOrphanIndexes(ctx, conn, actual, desiredByName, store.DerivedUnique, opts)
	if err != nil {
		return nil, err
	}
	outcomes = append(outcomes, drops...)

	indexOutcomes, err := reconcileIndexes(ctx, conn, desired, opts)
	if err != nil {
		return nil, err
	}
	return append(outcomes, indexOutcomes...), nil
}

// reconcileIndexes reconciles every non-unique derived index family: query,
// empty-value, list and external-ref. Each owns its own name prefix, so none
// drops another's indexes.
func reconcileIndexes(
	ctx context.Context, conn *pgxpool.Conn, desired []store.DerivedObjectSpec, opts store.ReconcileOptions,
) ([]store.DerivedObjectOutcome, error) {
	var outcomes []store.DerivedObjectOutcome
	for _, family := range []indexFamily{queryIndexFamily, emptyIndexFamily} {
		familyOutcomes, err := reconcileQueryIndexes(ctx, conn, desired, opts, family)
		if err != nil {
			return nil, err
		}
		outcomes = append(outcomes, familyOutcomes...)
	}
	listOutcomes, err := reconcileListIndexes(ctx, conn, desired, opts)
	if err != nil {
		return nil, err
	}
	outcomes = append(outcomes, listOutcomes...)
	xrefOutcomes, err := reconcileXrefIndexes(ctx, conn, desired, opts)
	if err != nil {
		return nil, err
	}
	return append(outcomes, xrefOutcomes...), nil
}

// reconcileListIndexes is reconcileQueryIndexes for [store.DerivedListIndex]
// specs, under its own name prefix so the two families never drop each
// other's indexes.
func reconcileListIndexes(
	ctx context.Context, conn *pgxpool.Conn, desired []store.DerivedObjectSpec, opts store.ReconcileOptions,
) ([]store.DerivedObjectOutcome, error) {
	desiredByName := make(map[string]store.DerivedObjectSpec)
	var outcomes []store.DerivedObjectOutcome
	for _, spec := range desired {
		if spec.Kind != store.DerivedListIndex {
			continue
		}
		if !safeDDLName(spec.Type) || len(spec.OrderBy) == 0 {
			outcomes = append(outcomes, unenforced(spec, "invalid list index shape"))
			continue
		}
		valid := true
		for _, property := range append(append([]string(nil), spec.Properties...), spec.OrderBy...) {
			if !safeDDLName(property) {
				valid = false
				break
			}
		}
		if !valid {
			outcomes = append(outcomes, unenforced(spec, "unsafe property name for DDL"))
			continue
		}
		desiredByName[listIndexName(spec)] = spec
	}

	actual, err := listOwnedIndexes(ctx, conn, derivedListPrefix)
	if err != nil {
		return nil, fmt.Errorf("pgstore: reconcile: list list-indexes: %w", err)
	}
	for _, name := range sortedNames(desiredByName) {
		spec := desiredByName[name]
		if _, ok := actual[name]; ok {
			outcomes = append(outcomes, store.DerivedObjectOutcome{Spec: spec, State: store.DerivedEnforced})
			continue
		}
		if opts.DryRun {
			outcomes = append(outcomes, store.DerivedObjectOutcome{
				Spec: spec, State: store.DerivedCreated, WouldChange: true,
			})
			continue
		}
		if _, createErr := conn.Exec(ctx, createListIndexDDL(name, spec)); createErr != nil {
			outcomes = append(outcomes, unenforced(spec, "index could not be created: "+createErr.Error()))
			continue
		}
		outcomes = append(outcomes, store.DerivedObjectOutcome{Spec: spec, State: store.DerivedCreated})
	}
	drops, err := dropOrphanIndexes(ctx, conn, actual, desiredByName, store.DerivedListIndex, opts)
	if err != nil {
		return nil, err
	}
	return append(outcomes, drops...), nil
}

// indexFamily is one rule that owns the indexes under prefix: the specs of
// kind, each named by name and created by ddl. single restricts a spec to
// exactly one property.
type indexFamily struct {
	kind   store.DerivedObjectKind
	prefix string
	single bool
	name   func(spec store.DerivedObjectSpec) string
	ddl    func(name string, spec store.DerivedObjectSpec) string
}

var queryIndexFamily = indexFamily{
	kind:   store.DerivedQueryIndex,
	prefix: derivedQueryPrefix,
	name:   func(spec store.DerivedObjectSpec) string { return queryIndexName(spec.Type, spec.Properties) },
	ddl:    createQueryIndexDDL,
}

var emptyIndexFamily = indexFamily{
	kind:   store.DerivedEmptyIndex,
	prefix: derivedEmptyPrefix,
	single: true,
	name:   func(spec store.DerivedObjectSpec) string { return emptyIndexName(spec.Type, spec.Properties[0]) },
	ddl:    createEmptyIndexDDL,
}

// reconcileQueryIndexes converges the indexes of family: it creates the
// missing indexes, then drops the owned indexes no spec names any more.
func reconcileQueryIndexes(
	ctx context.Context, conn *pgxpool.Conn, desired []store.DerivedObjectSpec, opts store.ReconcileOptions,
	family indexFamily,
) ([]store.DerivedObjectOutcome, error) {
	desiredByName := make(map[string]store.DerivedObjectSpec)
	var outcomes []store.DerivedObjectOutcome
	for _, spec := range desired {
		if spec.Kind != family.kind {
			continue
		}
		spec.Properties = slices.Clone(spec.Properties)
		slices.Sort(spec.Properties)
		spec.Properties = slices.Compact(spec.Properties)
		if !safeDDLName(spec.Type) || len(spec.Properties) == 0 || (family.single && len(spec.Properties) != 1) {
			outcomes = append(outcomes, unenforced(spec, "invalid static query index shape"))
			continue
		}
		valid := true
		for _, property := range spec.Properties {
			if !safeDDLName(property) {
				valid = false
				break
			}
		}
		if !valid {
			outcomes = append(outcomes, unenforced(spec, "unsafe property name for DDL"))
			continue
		}
		desiredByName[family.name(spec)] = spec
	}

	actual, err := listOwnedIndexes(ctx, conn, family.prefix)
	if err != nil {
		return nil, fmt.Errorf("pgstore: reconcile: list %s indexes: %w", family.kind, err)
	}
	for _, name := range sortedNames(desiredByName) {
		spec := desiredByName[name]
		if _, ok := actual[name]; ok {
			outcomes = append(outcomes, store.DerivedObjectOutcome{Spec: spec, State: store.DerivedEnforced})
			continue
		}
		if opts.DryRun {
			outcomes = append(outcomes, store.DerivedObjectOutcome{
				Spec: spec, State: store.DerivedCreated, WouldChange: true,
			})
			continue
		}
		if _, createErr := conn.Exec(ctx, family.ddl(name, spec)); createErr != nil {
			outcomes = append(outcomes, unenforced(spec, "index could not be created: "+createErr.Error()))
			continue
		}
		outcomes = append(outcomes, store.DerivedObjectOutcome{Spec: spec, State: store.DerivedCreated})
	}
	drops, err := dropOrphanIndexes(ctx, conn, actual, desiredByName, family.kind, opts)
	if err != nil {
		return nil, err
	}
	return append(outcomes, drops...), nil
}

// dropOrphanIndexes drops the indexes in actual that desired no longer names.
// Every family calls it after its creates, so a shape change that renames an
// index builds the new one before the old one goes (TKT-J7R3HK6). A create
// that fails is reported unenforced and the old index is still dropped.
func dropOrphanIndexes(
	ctx context.Context, conn *pgxpool.Conn, actual map[string]struct{}, desired map[string]store.DerivedObjectSpec,
	kind store.DerivedObjectKind, opts store.ReconcileOptions,
) ([]store.DerivedObjectOutcome, error) {
	var outcomes []store.DerivedObjectOutcome
	for _, name := range sortedNames(actual) {
		if _, ok := desired[name]; ok {
			continue
		}
		out := store.DerivedObjectOutcome{
			Spec: store.DerivedObjectSpec{Kind: kind}, State: store.DerivedDropped,
			Reason: "index " + name + " no longer declared", WouldChange: opts.DryRun,
		}
		if !opts.DryRun {
			if _, err := conn.Exec(ctx, `DROP INDEX IF EXISTS `+quoteIdent(name)); err != nil {
				return nil, fmt.Errorf("pgstore: reconcile: drop %s: %w", name, err)
			}
		}
		outcomes = append(outcomes, out)
	}
	return outcomes, nil
}

func listOwnedIndexes(ctx context.Context, conn *pgxpool.Conn, prefix string) (map[string]struct{}, error) {
	rows, err := conn.Query(ctx, `SELECT indexname FROM pg_indexes
		WHERE schemaname = current_schema() AND indexname LIKE $1`, prefix+`%`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = struct{}{}
	}
	return out, rows.Err()
}

// createQueryIndexDDL is the shape a static query's equality filters seek:
// face, then the filtered properties, then id. The trailing id makes the
// matching rows come out in id order, the order every unsorted row query
// returns (TKT-CKLZMWB). Without it, a query that pages or stops early
// (`ORDER BY id LIMIT n`) had to read and sort every matching row for each
// page, so reading k pages of a match cost k times the whole match.
func createQueryIndexDDL(name string, spec store.DerivedObjectSpec) string {
	expressions := make([]string, 0, len(spec.Properties))
	guards := make([]string, 0, len(spec.Properties)+1)
	guards = append(guards, "type = "+quoteLiteral(spec.Type))
	for _, property := range spec.Properties {
		expressions = append(expressions, "(properties->>"+quoteLiteral(property)+")")
		guards = append(guards, "jsonb_typeof(properties->"+quoteLiteral(property)+") = 'string'")
	}
	return "CREATE INDEX IF NOT EXISTS " + quoteIdent(name) + " ON entities (face, " +
		strings.Join(expressions, ", ") + ", id) WHERE " + strings.Join(guards, " AND ")
}

// emptyIndexName is the deterministic name of the empty-value index on one
// property of entityType.
func emptyIndexName(entityType, property string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(derivedIndexShape))
	_, _ = h.Write([]byte{'\x00'})
	_, _ = h.Write([]byte(entityType))
	_, _ = h.Write([]byte{'\x00'})
	_, _ = h.Write([]byte(property))
	return derivedEmptyPrefix + hex.EncodeToString(h.Sum(nil)[:16])
}

// createEmptyIndexDDL indexes the rows of spec's type whose one property is
// empty, keyed like createQueryIndexDDL on face then id. Its predicate is
// emptyCond, the empty arm [store.PropEqualOrEmpty] renders, so a BitmapOr
// of this index and the query index answers the whole predicate.
func createEmptyIndexDDL(name string, spec store.DerivedObjectSpec) string {
	property := quoteLiteral(spec.Properties[0])
	empty := emptyCond("(properties->>"+property+")", "(properties->"+property+")")
	return "CREATE INDEX IF NOT EXISTS " + quoteIdent(name) + " ON entities (face, id) WHERE type = " +
		quoteLiteral(spec.Type) + " AND " + empty
}

// listOwnedUniqueIndexes returns the set of this schema's unique-rule indexes.
// It is scoped to current_schema() so a store sharing a database with other
// schemas never sees — and so never drops — another schema's owned indexes.
func listOwnedUniqueIndexes(ctx context.Context, conn *pgxpool.Conn) (map[string]struct{}, error) {
	rows, err := conn.Query(ctx,
		`SELECT indexname FROM pg_indexes
		 WHERE schemaname = current_schema() AND indexname LIKE $1`,
		derivedUniquePrefix+`%`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = struct{}{}
	}
	return out, rows.Err()
}

// createUniqueIndex issues the partial unique expression index for spec. The
// predicate is EMPTY-EXEMPT (`... <> ” AND ... IS NOT NULL`) to match the
// application scan's semantics, which skip empty/absent values — so the two
// enforcement paths agree. A failure is almost always pre-existing duplicate
// values: it is reported as unenforced (with a blocking count, and sample
// values only if the operator opted in), NEVER returned as an error, so a
// derived-schema problem cannot fail store-open.
func createUniqueIndex(
	ctx context.Context, conn *pgxpool.Conn, spec store.DerivedObjectSpec, name string, showValues bool,
) store.DerivedObjectOutcome {
	// The empty-exempt predicate (`<> '' AND IS NOT NULL`) MUST stay in lockstep
	// with the WHERE clause in uniqueViolators: the index defines what collides,
	// and uniqueViolators must count exactly the rows the index would reject, or
	// a dry-run's prediction drifts from what a create actually does. They can't
	// share one string (this interpolates quoted literals; that binds $1/$2), so
	// keep them identical by hand.
	// PER-FACE. `face` is an index KEY column, not a predicate: two
	// ENTITIES may not share the value within one face, and two faces of ONE
	// entity never collide because a copied state legitimately carries its
	// family's value. This must stay in lockstep with
	// entitymanager.checkUniqueProperties, which implements the same rule in
	// Go and is the only enforcement on the backends without this index.
	//
	// It was `WHERE face = ''` — family-scoped via the bare row — which
	// enforced NOTHING once a type declaring faces stopped storing a row
	// there (BUG-HC6I2T). Whether an operator can select the stronger
	// per-entity reading is TKT-HXT2P9.
	//
	// TRAP (TKT-WAV8XP PR-C, RULING 4): this one STRUCTURALLY CANNOT be
	// worlded, which is a stronger statement than "we chose not to".
	// It is a PARTIAL INDEX predicate baked into the index definition at
	// CREATE time; a partial index cannot reference a runtime parameter,
	// so there is no expression here that could take a per-query
	// WorldScope even in principle. A world-aware uniqueness rule would
	// need a different mechanism entirely (one index per world, or a
	// deferred constraint trigger) — not an edit to this predicate.
	// Stated explicitly because it is the question a reader re-opens
	// every time they sweep this file.
	ddl := fmt.Sprintf(
		`CREATE UNIQUE INDEX IF NOT EXISTS %s ON entities (type, (properties->>%s), face) `+
			`WHERE type = %s AND properties->>%s <> '' AND properties->>%s IS NOT NULL`,
		quoteIdent(name),
		quoteLiteral(spec.Property),
		quoteLiteral(spec.Type),
		quoteLiteral(spec.Property), quoteLiteral(spec.Property))

	if _, err := conn.Exec(ctx, ddl); err != nil {
		return unenforcedFromCreateErr(ctx, conn, spec, err, showValues)
	}
	return store.DerivedObjectOutcome{Spec: spec, State: store.DerivedCreated}
}

// predictUniqueCreate reports what a create WOULD do for a dry-run: enforced if
// no violators exist, unenforced (with counts) otherwise. It never issues DDL.
func predictUniqueCreate(
	ctx context.Context, conn *pgxpool.Conn, spec store.DerivedObjectSpec, _ string, showValues bool,
) store.DerivedObjectOutcome {
	count, samples, err := uniqueViolators(ctx, conn, spec, showValues)
	if err != nil {
		// A prediction failure is non-fatal: report unenforced with the reason.
		return unenforced(spec, "could not check for duplicates: "+err.Error())
	}
	if count == 0 {
		return store.DerivedObjectOutcome{Spec: spec, State: store.DerivedCreated, WouldChange: true}
	}
	out := unenforced(spec, "pre-existing duplicate values would block this constraint")
	out.BlockingCount = count
	out.SampleValues = samples
	out.WouldChange = true
	return out
}

// unenforcedFromCreateErr turns a failed CREATE into an unenforced outcome. It
// re-queries for the blocking duplicate groups so the operator learns WHY the
// index could not be built (a count, and sample values only on opt-in).
func unenforcedFromCreateErr(
	ctx context.Context, conn *pgxpool.Conn, spec store.DerivedObjectSpec, createErr error, showValues bool,
) store.DerivedObjectOutcome {
	out := unenforced(spec, "constraint could not be created: "+createErr.Error())
	if count, samples, err := uniqueViolators(ctx, conn, spec, showValues); err == nil && count > 0 {
		out.Reason = "pre-existing duplicate values block this constraint"
		out.BlockingCount = count
		out.SampleValues = samples
	}
	return out
}

// uniqueViolators counts the value groups that violate the (type, property)
// uniqueness (>1 row sharing a non-empty value), and — only when showValues —
// returns a bounded sample of those values. The count is EXACT (not capped), so
// the operator sees the true scale of the blocking data; only the sample values
// are limited. The values are entity content, so they are surfaced ONLY on
// explicit operator opt-in and never by default.
func uniqueViolators(
	ctx context.Context, conn *pgxpool.Conn, spec store.DerivedObjectSpec, showValues bool,
) (count int, samples []string, err error) {
	// Exact, uncapped count of blocking value groups.
	const countQ = `
		SELECT count(*) FROM (
			SELECT 1 FROM entities
			WHERE type = $1 AND properties->>$2 <> '' AND properties->>$2 IS NOT NULL
			GROUP BY properties->>$2, face
			HAVING count(*) > 1
		) g`
	if cErr := conn.QueryRow(ctx, countQ, spec.Type, spec.Property).Scan(&count); cErr != nil {
		return 0, nil, cErr
	}

	if !showValues || count == 0 {
		return count, nil, nil
	}

	// A small sample of the offending values (opt-in only).
	const sampleQ = `
		SELECT properties->>$2 AS val
		FROM entities
		WHERE type = $1 AND properties->>$2 <> '' AND properties->>$2 IS NOT NULL
		GROUP BY properties->>$2, face
		HAVING count(*) > 1
		ORDER BY count(*) DESC
		LIMIT 5`
	rows, err := conn.Query(ctx, sampleQ, spec.Type, spec.Property)
	if err != nil {
		return count, nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var val string
		if err := rows.Scan(&val); err != nil {
			return count, nil, err
		}
		samples = append(samples, val)
	}
	return count, samples, rows.Err()
}

// SetUniqueSpecProvider records the current metamodel's unique (type, property)
// pairs so the write path can attribute a derived-unique-index violation to a
// property (see mapUniqueViolation). The wiring layer calls it once at
// store-open. It is published via an atomic face and is safe to call
// concurrently with writes (a metamodel reload could re-publish here), but the
// current wiring does NOT re-invoke it on a live schema reload — see
// the note on boot-only reconciliation at [derivedSchema.Reconcile]. Passing nil clears it
// (a violation then degrades to a property-less UniquePropertyError).
func (s derivedSchema) SetUniqueSpecProvider(specs []store.DerivedObjectSpec) {
	s.uniqueSpecs.set(specs)
}

// uniqueSpecs holds the current metamodel's (type, property) unique pairs.
// The write path uses it to map a derived-unique-index violation (SQLSTATE
// 23505 on a rela_derived_uniq__* index) back to the property name.
//
// The zero value holds none: violations then degrade to a property-less
// UniquePropertyError (still a conflict), never a panic. The atomic pointer
// lets a metamodel reload swap the pairs without a lock, and the concurrent
// write path never sees a torn value.
type uniqueSpecs struct {
	published atomic.Pointer[[]store.DerivedObjectSpec]
}

func (u *uniqueSpecs) set(specs []store.DerivedObjectSpec) {
	if specs == nil {
		u.published.Store(nil)
		return
	}
	cp := append([]store.DerivedObjectSpec(nil), specs...)
	u.published.Store(&cp)
}

// current returns the last-published unique pairs (nil if none).
func (u *uniqueSpecs) current() []store.DerivedObjectSpec {
	if p := u.published.Load(); p != nil {
		return *p
	}
	return nil
}

// mapConflict maps a write error to the right conflict sentinel. A non-23505
// error is returned unchanged (nil stays nil). A 23505 on an owned derived
// unique index (rela_derived_uniq__*) becomes a store.UniquePropertyError naming
// the property; any other 23505 (the entity-id indexes, the primary key) stays
// store.ErrConflict — preserving the existing "already exists" contract. The
// property is recovered by recomputing every current-metamodel unique index
// name and matching (NO persisted registry), so a rolling deploy against a
// peer-created index this process's metamodel does not know about degrades to a
// property-less UniquePropertyError (still a conflict), never a 500 or a
// misattributed property (RR-B5Y6DZ). The raw pgErr.Detail — which echoes the
// colliding VALUE — is never propagated (enumeration-oracle, RR-3NB0P9).
func (u *uniqueSpecs) mapConflict(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return err
	}
	return mapUniqueViolation(pgErr.ConstraintName, u.current())
}

// mapUniqueViolation classifies a 23505's constraint name. See mapConflict.
// An external-ref index (rela_derived_xref__*) maps the same way: the 422
// names the property only, never the entity holding the id.
func mapUniqueViolation(constraintName string, metaPairs []store.DerivedObjectSpec) error {
	if !strings.HasPrefix(constraintName, derivedUniquePrefix) &&
		!strings.HasPrefix(constraintName, derivedXrefPrefix) {

		return store.ErrConflict
	}
	for _, p := range metaPairs {
		name := uniqueIndexName(p.Type, p.Property)
		if p.Kind == store.DerivedExternalRefUnique {
			name = xrefIndexName(p.Type, p.Property)
		}
		if name == constraintName {
			return store.UniquePropertyError{Property: p.Property}
		}
	}
	// Owned-prefix index we can't attribute to a current declaration: still a
	// uniqueness conflict, just unnamed.
	return store.UniquePropertyError{}
}

// unenforced builds a bare unenforced outcome.
func unenforced(spec store.DerivedObjectSpec, reason string) store.DerivedObjectOutcome {
	return store.DerivedObjectOutcome{Spec: spec, State: store.DerivedUnenforced, Reason: reason, WouldChange: true}
}

// sortedNames returns the map keys sorted, for deterministic output.
func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// quoteIdent double-quotes a SQL identifier, doubling any embedded quote. Used
// for the index NAME (which we generate, so it is already safe, but quoting is
// correct hygiene).
func quoteIdent(id string) string {
	return `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
}

// quoteLiteral single-quotes a SQL string literal, doubling any embedded single
// quote. Used for the entity type and JSON property key interpolated into DDL
// (which cannot be bound as parameters). The metamodel's ValidateSchemaName has
// already rejected quotes/backslashes/control chars, so this is defense in depth.
func quoteLiteral(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `''`) + `'`
}
