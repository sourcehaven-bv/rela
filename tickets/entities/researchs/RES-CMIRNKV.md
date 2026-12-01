---
id: RES-CMIRNKV
type: research
title: Should rela have a before-save hook that changes or refuses a write?
summary: Recommend a pure Lua before-save hook (no bindings or capabilities, short deadline, before the Tx); the earlier objection citing a standing no-Lua rule was wrong
status: done
---

## Problem

PocketBase's `pb_hooks` let code change or refuse a record before it is saved
(`onRecordCreate` / `onRecordUpdate` with `e.next()`). rela covers most other
hook uses with triggers, `enforce: write` validations, actions and schedules.
The open question: does rela need a before-save hook that runs on a write and
may (a) change the incoming values, such as normalising an e-mail or computing a
slug, or (b) refuse the write with a message? If so, in what language and at
which point of the write path?

## Context

### Where a write runs today (updateCore, internal/entitymanager/manager.go)

```text
PatchEntity: read raw -> read gate -> lock guard -> authorize -> field gate -> merge
updateCore:  storeDecimals -> Computed.Evaluate -> structural validation
             -> Automations.Process (trigger `set` folded into e) -> Computed again
             -> validation (mode, enforce: write) -> Transitions.EnforceUpdate
             -> beginUpdate (UpdateHook.PrepareUpdate, outside Tx)
             -> writeChecked: store.Tx { unique, relation rules, write, audit, TxHooks }
             -> cascade (inline scripts, relate, create, piles, notify) after commit
```

createCore has the same shape, except that `created` triggers write after the
row is stored (docs/schema.md, enforce: write).

Facts that decide the design:

1. **A pre-save, in-flight seam already exists.** Trigger `set` outputs are
folded into the entity before the store transaction, as part of the same write
and the same audit record, attributed `automation:<name>`. Only their values are
limited: YAML scalars with `{{new.x}}` placeholders, no functions.
2. **A sandboxed expression engine already runs on the write path.**
`computed:` properties are `internal/predicate` programs: a Lua-expression
subset with no I/O, fixed depth and step budgets, static dependencies and
SQL-portability metadata. They run in updateCore before validation. But a
computed property is read-only: it cannot normalise a field the user authors.
3. **Refusal already exists declaratively.** `enforce: write` validations refuse
with 422 `validation_failed`, using `when_condition` / `then_condition`
predicate expressions and `related(...)`. The message names the rule and quotes
its `description`.
4. **Enforced validations refuse Lua, as a first-version limit.**
`internal/metamodel/loader.go` rejects `lua`, `lua_file`, `lua_args` on an
enforced rule with the text "Lua never runs on the write path". That comes from
TKT-5CESLHD (PR #2111), which gives no further reason and has no decision
entity. The same ticket also refused `related(...)`, which was later allowed.
CLAUDE.md forbids user Lua on the read path and says Lua takes part at write
time. Inline trigger `script` outputs already run Lua in the saving request,
after commit, and write through the Mutator as a second, separately audited
write.
5. **The Lua runtime is not a tight sandbox for this use.** `internal/lua/bounds.go`:
no allocator hook, so `..` doubling and table building are bounded only by the
timeout (DefaultTimeout 30 s; validations use 5 s). Capabilities (http, ai,
mail, write_file, secrets) are opt-in but exist. Building a runtime per write is
not free.
6. **Predicate has no string transforms.** Host functions are `match`, `regex`,
`fuzzy`, `contains`, `len`, `today`, `now`, `days_between`, `date_add`,
`rrule_next`. There is no `lower`, `trim`, `replace` or `slug`.

### Rules the design must keep (CLAUDE.md, entitymanager/CLAUDE.md, dataentry/CLAUDE.md)

- No slow I/O inside `store.Store.Tx` (postgres holds a connection and the
advisory write lock for the whole callback).
- External side effects go on `jobs.Queue`.
- No user Lua on the read path; Lua takes part at write time (CLAUDE.md).
- PatchEntity semantics: unnamed properties are preserved; a hook must not
become a read-modify-write that can clobber hidden fields.
- Audit attribution: a system-derived value is a system write, not the caller's.
- Field gate constrains caller-authored changes only; automation-derived values
are not gated.
- Write-validation policy: hard structural errors 400, rule failures 422,
soft conditions 200 with warnings.

### Prior art

- PocketBase: JS (goja) hooks, synchronous, inside the request, full DB access,
`e.next()` chaining. Powerful, and it is the source of its well-known footguns:
slow hooks hold the SQLite write lock; hooks can call `$http`.
- Postgres `BEFORE` triggers: a row function that may modify `NEW` or raise.
Runs inside the transaction; the same "no slow work" discipline.
- Airtable/Notion formulas and Directus "filter" hooks: the declarative
approach covers normalisation with a string-function library.

## Options

### Option A: Do nothing; document the recipes

Use `computed:` for derived values (slug as a separate read-only property),
`enforce: write` for refusal, and an inline `script` trigger for the rest.

- Pros: zero code; keeps every current invariant.
- Cons: cannot normalise an authored field in place (`email` lower-cased); a
slug must live in a second property; an inline script rewrite is a second write
and a second audit record, and it runs after commit, so validation and `unique:`
see the un-normalised value.
- Effort: none (the sibling hooks-recipes docs page).

### Option B: Expression-valued `set` in triggers, plus string functions in predicate (recommended)

Two small, independent changes:

1. Add string host functions to `internal/predicatefns`: `lower`, `upper`,
`trim`, `replace(s, old, new)`, `slug(s)`, `substr`, and `regex_replace` with
RE2 (linear time). Pure, deterministic, no I/O, inside the existing step and
depth budget, with a cap on result length.
2. Let a trigger `set` take an expression per property, compiled at load with
`CompileValue` against the property's declared type:

   ```yaml
   triggers:
     normalise-contact:
       on: { entity: contact, created: true, updated: true }
       outputs:
         - set:
             expressions:
               email: lower(trim(entity.email))
               slug: entity.slug or slug(entity.title)
   ```

Refusal stays with `enforce: write`, which already takes predicate conditions.
Optionally add a `message:` key to an enforced rule so the 422 can say more than
the description; it must not interpolate property values (the current rule: the
message never quotes a value).

- Where it runs: the existing Automations.Process step, before validation,
transitions, `unique:` and the Tx. So validation and uniqueness see the
normalised value, and nothing new runs inside the transaction.
- Order: caller change -> computed -> triggers (`set` values and expressions,
rule order, last wins) -> computed again -> validation and `enforce: write` ->
transitions -> Tx. This is the documented order; nothing new to learn.
- Audit: the write is one record, as `set` is today; the trigger name is
recorded as `automation:<name>`.
- Field gate: unchanged. Trigger writes are system writes and not gated, as
now. An expression that reads a field hidden from the caller can disclose it
into a visible field; the same warning as computed properties applies, and the
loader can warn like it does for enforced rules over `visible:` fields.
- PatchEntity: the expression reads the merged raw entity, so it sees
properties the patch did not name; it writes only the property it names. No
read-modify-write.
- Backends: pure Go evaluation outside the Tx, identical on fs, memory,
sqlite and postgres. Expressions are SQL-portable metadata only; no backend
work.
- Creates (verified): `createFollowUps` runs `created` triggers after
createCore has stored the row, and `writeAutomationProperties` stores their
`set` values as a second write (manager.go, CreateEntity godoc). So on create
the raw value is stored first, `unique:` and `enforce: write` judge it, and a
normalising rule cannot prevent a duplicate. Option B therefore needs a
pre-write fold for `created` rules whose outputs are only `set` (values or
expressions): evaluate them inside createCore after defaults and before
validation, as updateCore does. Rules with other outputs keep their current
after-store timing. The fold must run after the id is minted, so `{{entity.id}}`
keeps working.
- Pros: reuses two existing, budgeted, load-checked seams; no Lua on the write
path; type-checked at load; static dependencies; cheap per write.
- Cons: not Turing-complete; a rule that needs a lookup across entities or a
loop over a list is out of scope (by design). Create-path parity is real work.
- Effort: M (functions S, expressions S-M, create-path fold M, docs S).

### Option C: A pure Lua `before_save` hook

A `hooks:` entry per type in `flows.yaml` names a Lua file. The hook gets the
proposed entity (`entity`) and the stored one (`old_entity`, nil on create) as
plain tables. It may change `entity`, or call `error("message")` to refuse.

- Where it runs: after the merge (PatchEntity) or after template defaults and
id minting (create), and **before structural validation**, computed properties,
triggers, `enforce: write`, transitions, `unique:` and the Tx. Running before
structural validation lets it fix an enum's case or trim a value that breaks a
format rule, which Option B cannot do. Never inside the Tx.
- Sandbox: `lua.NewSandbox` with no rela bindings and no capabilities, so no
graph reads, http, ai, mail, files or secrets. This is a new runtime mode in
which `capabilities:` is refused when the project loads. Each call gets a fresh
environment table, so no globals carry over between writes. A short ctx deadline
(for example 50 ms) works as the instruction cap, because gopher-lua checks ctx
between instructions.
- Cost (measured 2026-11-30, M-series laptop, small normalise-and-check hook):
114 µs and 228 KB per call on a fresh state, and 6 µs and 8 KB with a pooled
state that keeps the compiled chunk. Both are small next to a postgres write.
Pool per hook file, and rebuild the pool on config reload.
- Result contract: rela diffs the table against the input. A changed key
becomes a set, nil becomes an unset, and an untouched key stays as it is. This
is the same `entity.Patch` shape as PatchEntity, so properties the caller did
not name are kept. The existing write checks still refuse changes to computed,
roll-up, external-ref and file properties, and structural validation then checks
the result.
- Refusal: `error(msg)` maps to 422 `validation_failed` with error type
`hook`. A timeout or a runtime error maps to 500 and is logged with the hook
name. A refusal must not fail open.
- Audit: one record per write. The hook's changes are system writes,
recorded as `hook:<name>` beside the caller, like `automation:<name>`. Like
trigger writes, they skip the field gate.
- Paths: create, update, patch, granted patch, batch and import creates.
Cascade writes by triggers and scripts run the hook too, so that every write
path is covered. Restore, copy and conversion are listed explicitly as covered
or not.
- Backends: pure Go, runs before the Tx, so fs, memory, sqlite and postgres
behave the same.
- Pros: one feature covers both changing and refusing a write. It can do
arbitrary logic: loops over lists, several fields at once, and coercing a value
before validation. PocketBase users already know the model. It reuses the
existing sandbox.
- Cons:
  - Memory is bounded only by the deadline (bounds.go: `..` and tables).
This is a risk from bugs in operator code. Users supply values, not code, and a
value cannot make a hook loop.
  - Hidden-to-visible laundering cannot be checked statically, as it can in
Option B. It is documented as an operator disclosure decision, as for computed
properties.
  - It adds a second place where values change before save. Its order
relative to triggers must be documented.
  - Users will ask for graph reads inside it. The answer is no: that would
be per-write I/O and needs the caller's visibility binding. A hook that needs
other entities belongs in an enforced rule using `related(...)`, or in a script
that runs after commit.
- Effort: M–L (runtime mode and pool, diff contract, the paths, audit label,
load checks, docs), plus a security review of the new mode.

### Option D: Allow Lua in `enforce: write` only

Lift the loader refusal so an enforced rule may run Lua to refuse.

- Pros: small.
- Cons: covers only refusal, needs the same sandbox mode as C, and leaves
value changes unsolved. If C is built, D comes for free as `error()`.

## Recommendation

**Corrected 2026-11-30.** The first version rejected Option C partly because it
would reverse a "standing decision". No such decision exists (see Context item
4), so that reason is withdrawn, and the cost objection is answered by the
measurement above.

Recommend **Option C**, a pure Lua before-save hook, as the PocketBase-style
feature. It is the only option that covers changing and refusing a write in one
place, including coercing a value before structural validation and checking
across several fields. The remaining objections are bounded: no bindings and no
capabilities, a short deadline, pooled states, the PatchEntity diff contract,
and before the Tx on every backend.

The tradeoff accepted: memory is bounded only by the deadline, and field
laundering cannot be checked statically. Both are risks from operator-written
code, not from user input.

Keep from Option B only the low-risk part, if wanted on its own: string
functions in predicate (literal regex patterns compiled at load, length caps),
which also help computed properties and conditions. `set.expressions:` and the
create-time fold of Option B are not needed once C exists.

## Threat model

Assets: entity values (including `visible:`-gated fields), write availability,
the audit trail's attribution, the postgres write lock.

| # | Threat | B | C |
|---|--------|---|---|
| T1 | A crafted value makes the hook spin or allocate (DoS of writes) | Step and depth budget per program; new string fns cap result length; RE2 is linear | Short ctx deadline caps instructions; memory bounded by deadline only; a value cannot make operator code loop unless the code loops over it |
| T2 | Slow work inside Tx holds the postgres advisory lock | Runs before Tx, pure CPU | Runs before Tx; no read bindings exist in the mode |
| T3 | Hook exfiltrates data (http, ai, mail) | No I/O exists in predicate | NewSandbox has no bindings; `capabilities:` refused at load |
| T4 | Hook copies a field hidden from the caller into a visible one | Possible, as with computed; load-time warning per `visible:` field read; operator-authored config | Same, harder to detect statically |
| T5 | Caller sets a value the field gate would refuse, via the hook | Expressions are operator config, not caller input; the gate still checks caller-authored names | Same |
| T6 | Refusal message leaks a stored value | `message:` without value placeholders; existing rule | `error()` text is operator-written; it may quote a value the caller cannot read; documented, like enforced rules over `visible:` fields |
| T7 | Misattributed audit | One record, `automation:<name>`, as `set` today | One record, `hook:<name>` |
| T8 | Injection of entity values as code | Values are bound data, never source (same as placeholders) | Same if `entity` is passed as a table |
| T9 | Config edited through Configure to add a hook | `flows.yaml` is operator config; Configure allowlist decides (configedit.md) | Same, but a Lua file is code |

Residual risk for B: T4, accepted and documented as for computed properties.

## Design review (2026-11-29)

Findings and how the recommendation changes:

- **Structural validation runs before triggers (significant).** updateCore
refuses a hard structural error before `processUpdateAutomation`, so a
normaliser cannot rescue an invalid enum or format value. Scope B to values that
are already structurally valid; enum or format coercion is out of scope unless
the structural check moves after the fold. The doc's order above omits this
first check.
- **The create fold changes behaviour (significant).** Today a `created` `set`
is a second write. A failure there returns KeptEntityError, and validation is
advisory. Folded, the same rule can refuse the create with 400 or 422, and one
audit record replaces two. This needs a changelog entry, and the fold must apply
only to `expressions:` (new) or sit behind an explicit opt-in. Existing `set`
rules must keep their timing.
- **Mixed-output rules (significant).** Fold the `set` part of every rule, or
refuse `expressions:` on a rule that has other outputs. Recommended: refuse at
load, so that timing never depends on the other outputs.
- **Regex and string growth (significant).** `regex` compiles its pattern on
every call. New functions take only literal patterns, compiled at load. Caps
apply to pattern, input and every intermediate result, not only the final value.
- **Hidden-field laundering (significant).** An expression that reads a
`visible:`-gated field and writes a field without the same gate is refused at
load, not only warned about.
- Minor items: cover the batch and import paths (batch.go calls
`createFollowUps`), cascade creates and conversions; pin nil semantics (nil
result means leave unchanged, never unset); `old` is nil on create;
`{{current_user}}` needs the bound Request before the write; per-face
evaluation; changelog for the new create order. Extend Option A with a computed
"normalised shadow" property marked `unique:`, which covers dedup with no new
engine work.

Revised recommendation at the time (superseded on 2026-11-30, see
Recommendation): Option B, narrowed. (1) String functions with literal patterns
and length caps. (2) `set.expressions:` evaluated in the existing update fold
and in a new create-time pre-write fold that runs only for `expressions:` rules;
it is refused at load on mixed-output rules and on hidden-to-visible flows. (3)
Refusal stays with `enforce: write` (optional `message:`).

The design review above judged Option B. If Option C is chosen, its own
`/design-review` must run before implementation. It should cover the pool's
environment isolation, the diff contract for lists and rows, the timeout
mapping, and the full list of write paths.

## Design review of Option C (2026-11-30)

Run by the security reviewer against `internal/lua` and `entitymanager`. I
checked the two isolation claims and the transaction claim against the code.
Each finding and the change it makes to Option C:

| # | Finding | Severity | Change to the design |
|---|---------|----------|----------------------|
| C1 | A pooled state shares the `string`, `table` and `math` tables, and the string metatable, across calls, so a value stored there leaks into the next write, possibly another principal's | significant | **No pooling.** One fresh state per call (measured at 114 µs). Drop the 6 µs figure from the cost case. |
| C2 | `getfenv` and `setfenv` are not removed (runtime.go:616 clears only the load functions) | significant | Hook mode removes `getfenv`, `setfenv`, `collectgarbage` and `require`. A test proves that a value written in call N is not visible in call N+1. |
| C3 | Cascade writes join the parent Tx (audittx.go:81), so a hook on a cascade write runs under the postgres write lock | significant | The hook runs **only at entry points outside a Tx**. At hook entry it asserts `store.TxView(ctx)==nil` and fails the write otherwise. Cascade writes (trigger `set`, trigger `create`, script Mutator writes) skip the hook. They are system writes and are documented as such, as trigger `set` already skips the field gate. A test pins the assertion. |
| C4 | Lua pattern functions run as one Go call, so they ignore the deadline and backtrack polynomially on a crafted value | significant | Hook mode removes `string.find`, `match`, `gmatch` and `gsub`. It offers RE2 helpers instead (`re.find`, `re.replace`), whose patterns must be literal and are compiled at load. Each string passed in is capped (for example 64 KiB), and every result is capped. |
| C5 | Memory is bounded only by the deadline | significant | A fresh state per call lets the GC take everything back. A registry cap, the input cap and the existing builder caps apply, and the deadline is cut to 20 ms. The remaining risk (`..` and tables built within 20 ms by operator code) is accepted and documented. |
| C6 | TOCTOU: the hook runs on the pre-Tx read, and a concurrent write may land before the Tx | significant | The write carries the version the hook saw as a CAS precondition (the existing `expectedVersion` path). On `VersionConflictError` the manager reruns the hook once on a fresh read, then returns 409. `unique:` and `enforce: write` remain the authority, and the hook is not a constraint. |
| C7 | The typing contract is undefined: decimals lose precision through Lua numbers, and absent and nil collapse into one | significant | Every value enters as its stored string form, and lists as arrays of strings. Rows, files and external refs are not passed in. The diff compares string forms, so an untouched value is never written. Assigning nil is an unset, and a key that was never present stays absent. Structural validation then checks the result. |
| C8 | Field-gate bypass through the hook | minor | Warn at load when a hook may assign a field that has a field rule. The audit keeps the caller's own field names separate from the hook's. |
| C9 | Refusal and runtime-error text can leak values | minor | Runtime errors and timeouts become a generic 500 and are logged on the server only. `error()` text is capped at 500 characters, with CR and LF stripped. Operator text that may quote a value is documented. |
| C10 | Write paths and config reload | minor | Tests in the archguard style list every Manager write method as hook-on or hook-off, each with a reason (copy, conversion, recreate, ApplyEntity, imports). A hook that does not compile fails the reload. |
| C11 | Recursion | nit | Answered by C3: cascade writes never run the hook. |

### Revised Option C

A per-type Lua hook, `hooks:` in `flows.yaml`, with these properties:

- **Environment:** a fresh `lua.NewSandbox` state per call, with no rela
bindings and no capabilities. `getfenv`, `setfenv`, `collectgarbage`, `require`
and the Lua pattern functions are removed, and RE2 helpers with literal patterns
replace them.
- **Inputs:** string-typed, capped.
- **Limits:** a 20 ms deadline.
- **When it runs:** at create, update, patch, granted patch, batch and import
entry points, before structural validation and outside any Tx, with an asserted
check. Cascade writes skip it.
- **Result:** diffed into an `entity.Patch` on string forms. The write is
CAS-guarded on the version the hook saw, with one rerun on conflict.
- **Errors:** `error()` is a 422 with capped text. Runtime errors and
timeouts are a 500.
- **Audit:** one record, labelled `hook:<name>`.

The recommendation stands with these changes. The cost per write is about 0.1
ms. What changes since the first draft:

- The hook does not cover cascade writes.
- Hook authors lose Lua patterns in exchange for RE2.

Both are needed to keep the postgres lock and the deadline honest.

### Implementation notes (TKT-ELLWKUM)

Two points of Option C changed when it was built:

- On a create, the hook runs after template defaults and the default status,
  but before the id is minted. A batch or linked create mints its ids inside
  the store transaction, and the hook must run outside it. The hook gets no id
  on a create or an update; its inputs are property values only.
- A hooked `UpdateEntity` (the whole-entity save) becomes a compare-and-swap
  on the version the hook saw, like `PatchEntity`, instead of last-writer-wins.
  The hook reruns once on a conflict; a second conflict is a 409.
