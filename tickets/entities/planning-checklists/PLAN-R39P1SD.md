---
id: PLAN-R39P1SD
type: planning-checklist
title: 'Planning: Sequence property: assign readable numbers such as INV/2026/0042 on create'
started: "2026-12-21"
completed: "2026-12-21"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In scope:

- A `sequence:` option on an entity property of `type: string`:

  ```yaml
  number:
    type: string
    sequence:
      format: "INV/{year}/{number:4}"
      reset: year          # never (default), year, month or day
      time_zone: Europe/Amsterdam   # default UTC
  ```

- Assignment on every manager create: CLI, HTTP, MCP, Lua, batch, linked
create, automation cascade, changeset apply, conversion to the type, and a copy
with `to: new <type>`.
- The property is read-only for every ordinary write.
- A data-migration step `assign_sequence: {entity, property, date_property}`
that numbers existing rows.

Out of scope:

- Changing entity ids. `id_type: sequential` stays as it is.
- Types that declare `faces:`. The loader refuses the combination, because
`unique:` holds per face and all faces of an entity must share one number (see
TKT-HXT2P9).
- Assigning the number at a later moment, such as when an invoice is posted.
- Taking the period from a date property instead of the creation time.
- One series per value of another property, such as one per journal.
- Protection against reuse across a change of `reset`, or after a move to
another backend. Both are documented limits.
- Web UI changes in rela-deck.

**Acceptance Criteria:**

1. A create gets the next number in the declared format. Two creates in 2026
give `INV/2026/0001` and `INV/2026/0002`.
2. With `reset: year`, the first create in 2027, judged in `time_zone`, gives
`INV/2027/0001`.
3. On postgres and sqlite, a create that fails leaves no gap: the next
successful create gets the number the failed one would have had.
4. On postgres and sqlite, a number is not given out again after its entity is
deleted or purged, also when it was the highest. This holds while `reset` stays
the same.
5. Concurrent creates from two processes on postgres give distinct,
consecutive numbers.
6. A create or update that sets or changes the property is refused with a 422
that names the property. A whole-entity save that carries the same value, or
omits it, passes and keeps the number. A clone gets its own number, and a
history restore keeps the current one.
7. A dry run and a proposed changeset create use no number. The apply assigns it.
8. An invalid declaration fails the schema load with a message that names the
property.
9. `assign_sequence` numbers rows without a value, ordered by `date_property`
and then id, in the period of that date. A second run changes nothing.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the code fixes the main choice, see below)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**

- Libraries: none needed. The work is one counter row and a small formatter.
- Odoo `ir.sequence` (from general knowledge, its source was not read) offers a
fast mode on a database sequence, which can leave gaps, and a gapless mode that
locks a counter row.
- A PostgreSQL `SEQUENCE` does not roll back, so it leaves gaps.
- rela already serializes: `Tx` in `internal/store/pgstore/tx.go` takes one
advisory lock per schema and rolls back on error. A counter row updated in that
transaction is gapless without extra locking, so there is no `gapless` option.
- `id_type: sequential` (`generateID`, `internal/entitymanager/core.go`) takes
the highest stored id plus one, outside the write transaction, and skips numbers
after a collision. It is not reused for that reason.
- Read-only properties: `internal/entitymanager/computed.go`.
- Atomic uniqueness: `unique: true` with a derived index (TKT-3Q0GP1).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. **Schema.** `PropertyDef.Sequence *SequenceDef` with `Format`, `Reset` and
`TimeZone`. The format is parsed at load. Its placeholders are `{number}`,
`{number:N}` with N from 1 to 12, `{year}`, `{month}` and `{day}`. Load rules:
   - exactly one `{number}`, no unknown placeholder, no control character, and
at most 64 characters;
   - the format holds exactly the date parts of the reset period (`month` needs
`{year}` and `{month}`, `never` has none). Otherwise two periods could give the
same value, or the stored values of one period could not be found by their text;
   - no digit or other placeholder directly next to `{number}`, so a stored
value parses in one way;
   - the type is `string`; the loader sets `Unique`, so `sequence:` implies it;
   - not a target of a copy's `fields:` or `set:`;
   - not combined with `list`, `required`, `default`, `computed`, `rollup`,
`values` or `format`, and not on a relation property, a record field or a row
field.
2. **Counter.** `store.SequenceProvider` returns a small `SequenceCounter`, as
`SoftDeleteProvider` does, because both database stores are at their method
limit. The counter has `Last(ctx, key)` and `Advance(ctx, key, n)`. `Advance`
never lowers the value. The key is type, property and period. pgstore and
sqlitestore keep it in a `sequence_counters` table in the tenant schema, reached
through the transaction view.
3. **Next number.** With a counter row, the candidate is last plus one. Without
one, or when a stored row already holds the candidate, it is the highest stored
number of the period plus one. So the normal path costs one lookup, and an
imported block costs one more query, whatever its size. Numbers below an
imported block can stay unused. The highest number comes from a new store query,
`HighestSequenceValue(type, property, prefix, suffix)`. The prefix and suffix
are the format rendered for the period. It counts soft-deleted rows and compares
as numbers. Postgres and sqlite run it as SQL, fsstore and memstore in Go.
Without a literal prefix it reads all rows of the type, once per period. fsstore
and memstore have no counter and use it on every create, so there a deleted
highest number can return.
4. **Assignment.** `createCoreOnce` opens `auditTx` for a type with a sequence.
Inside it: read the next number, set the property, evaluate the computed
properties and validate again with the same hard and soft split, then run
`writeChecked`, which joins the transaction. `Advance` runs directly after
`CreateEntity` succeeds, before the audit record and the create hook. When an
import takes the number at that moment, the unique index refuses it. The create
then retries as it does for a lost id. Changeset apply and the other creates
already go through `createCoreOnce`. Two paths call the helper themselves:
`applyCopy` when it creates the target, before its unique check, and the
conversion flow before it evaluates computed properties. Before-save hooks do
not see the number. This is documented.
5. **Read-only.** `PropertyDef.IsDerived()` covers computed, roll-up and
sequence. Each of the roughly 35 places that test `Computed` or `Rollup` is
reviewed and moved to it where the meaning is "nobody may author this".
   - A create or patch that names the property is refused.
   - A whole-entity update that omits it keeps the stored number (`pinStored`).
Another value is refused.
   - The clone handler drops it. A restore onto a live row leaves it out of both
the set and the unset list. `RecreateEntity` keeps the old number.
   - Imports and migrations write below the manager and may carry numbers.
6. **Migrations.** `assign_sequence` takes the period from `date_property`, which
is required when the format has a date part. Rows without that date are skipped
and reported. Each batch updates its rows and the counter in one transaction.
Computed properties of those rows are evaluated in the step. `rename_property`
and `rename_entity_type` merge the counters in a transaction of their own: the
target becomes the highest of both. A split rename keeps the source counter. All
of this can run twice safely.
7. **Wire.** The schema API and the MCP schema tool expose `sequence: true`. The
property is reported as not writable.

**Alternatives rejected:**

- Highest stored value plus one on every backend: a deleted number returns.
- `state.KV` for the counter: it writes on its own connection, outside the
transaction, so it would not roll back.
- A template on the id: ids cannot contain `/`, and relations point at them.

**Files to modify:**

- `internal/metamodel/`: new `sequence.go`; `types.go`, `loader.go`,
`shapeprojection.go`, `shapecompare.go`, `copies.go`, `conversions.go`
- `internal/store/`: new `sequence.go`; `storetest` gets a conformance suite
- `internal/store/pgstore/`: new `sequence.go` and one migration
- `internal/store/sqlitestore/` and `internal/sqlitedb/sqlitedb.go`
- `internal/entitymanager/`: new `sequence.go`; `core.go`, `computed.go`,
`copy.go`, `copy_apply.go`, `conversion_flow.go`
- `internal/httpapi/write_handler.go`, `history_restore.go`, `affordances.go`;
`internal/cli/restore.go`
- `internal/datamigration/steps.go`, and the places that test `Computed`
- `internal/cli/db_importfs_sqlite_test.go`: list the new table
- `docs-project/` sources for the schema and data-migration pages

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**

- The declaration comes from the operator's `schema.yaml`. Placeholders,
`reset` and `time_zone` are checked against allowlists at load.
- A caller cannot supply the number. The write path refuses it.
- Stored values are read back when a period has no counter. Only an exact match
of the format counts, and a number above the int64 range is ignored.

**Security-Sensitive Operations:**

| Threat | Handling |
| --- | --- |
| A caller forges or changes a number | Read-only on every manager write, automations and Lua included |
| A caller uses up numbers with refused creates | Numbers are read after authorization, and a refused create rolls back |
| A caller learns how many entities exist from the numbers | Accepted and documented, as with sequential ids. `visible:` can hide the property |
| A refusal reveals a hidden entity's number | The skip is silent. The unique error withholds the value, as today |
| One tenant reads or moves another's counter | The table lives in the tenant schema |
| SQL injection through type or property names | Bound parameters only |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

- 1, 2: manager tests with a fixed `Clock`, on both sides of New Year in
`Europe/Amsterdam` and in UTC.
- 3, 4: a `storetest` suite plus manager tests on sqlite and postgres. One
forces a failure after the number was read, one deletes the highest row.
- 5: `TestSequenceConcurrentCreates` on postgres with two pools, so that the
race gate selects it by name.
- 6: table tests over CLI, HTTP, MCP, Lua and automation writes, plus clone,
restore onto a live row, and a save by a reader who cannot see the number.
- 7: `ValidateCreate` and `Changesets.Plan` leave the counter unchanged, and
`TestApply_` cases assign.
- 8: a loader table with one case per load rule.
- 9: a migration test that runs twice, one that stops between batches, and
rename tests for a merge and a split.

**Edge Cases:**

- The number outgrows its width: `{number:4}` gives `10000`. Order is numeric
when the next number is looked up, never by text.
- Two sequences on one type count separately.
- A batch of creates of one type gives consecutive numbers.
- An imported block of 10,000 numbers above the counter: the next create passes
it with a fixed number of queries (budget test).
- `format` changes within a period: the count continues.
- `reset` changes: the new period starts from the stored values that match. A
purged number can return then (documented).
- A lost id collision retries without using a number.

**Negative Tests:**

- Setting the property on create, patch or whole-entity update gives a 422.
- Each load rule has a schema that breaks it.
- The counter at the int64 maximum fails the create instead of wrapping.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

- A create path misses the assignment. Mitigation: one helper, and a test that
creates through every path listed in scope.
- A place that tests `Computed` is overlooked, so the field looks editable.
Mitigation: an archguard test that pins direct reads of `Computed`.
- The first create of a period scans stored values under the write lock.
Mitigation: `HighestSequenceValue` in SQL and a budget test.
- Users read "gapless" as "no gaps after a delete". Mitigation: the docs say
that only failed creates leave no gap.

Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** the schema reference (property options, and a pointer
from the ID types section), the data-migration page, and the postgres and sqlite
backend pages. `docs/` is generated, so the edits go in `docs-project/`.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-RF0VOFX, RR-D9IICCJ, RR-EJV2YN7, RR-EIUDELB,
RR-AT1YOEL, RR-LJJ12TE, RR-YPFH5G3, RR-GPRKBW4, RR-7TXI0K3, RR-U3LIUBG,
RR-29OJX6D (addressed in this plan), RR-YALORZG (deferred)
