# entitymanager — rules for new code

`entitymanager.Manager` is the "human intent" write path: it runs
automations and validation on top of `store.Store`, emits the audit log,
and consults the ACL. All entity/relation writes go through here — do not
write directly to `store.Store` from a write path, or the audit record
won't be emitted.

## Which write method

| Situation | Method |
|---|---|
| Changing a SUBSET of properties | `PatchEntity` |
| Caller legitimately owns the whole entity (form save rendering every field) | `UpdateEntity` |
| Bringing a deleted face back at its own id (history restore) | `RecreateEntity` |

**Default to `PatchEntity`.** It takes an `entity.Patch` (`Properties`
upserts, `MetaUnset` removes, `Content` is a `*string` tri-state), does its
own write-prep read, and merges against the raw stored entity. Properties
the patch does not name are preserved regardless of whether the caller
could read them — so a caller holding a redacted view cannot erase what it
cannot see. `UpdateEntity` gives you no such protection: it saves exactly
the entity you hand it, so every property you failed to carry across is
gone.

`UpdateEntity` and `PatchEntity` share `updateCore`, so they cannot drift
on validation, automation, transitions, unique checks, audit, or cascade.
Attribution and authorization deliberately stay in the entry points —
`updateCore` has no ACL check, mirroring `createCore`. Do not move them in:
`PatchEntity` must authorize early (it needs the stored type for the ACL
subject), so an authorize inside the core would double-authorize and emit
two `denied-write` rows for one denial.

All three build the update question with `entityUpdateRequest`.
`AuthorizeUpdate` asks the same question through `authorizeAndAudit`
without writing, for a boundary that wants to refuse a denied caller before
it spends work (the data-entry PATCH). It returns an `UpdateGrant`, and
`UpdateGrant.PatchEntity` skips the write's own ACL check when the stored
row and the ctx principal are the ones granted, so the update asks the ACL
once. Only `AuthorizeUpdate` can make a grant (unexported fields), so Lua,
MCP and CLI writes through `PatchEntity`/`UpdateEntity` always authorize.
Do not replace the grant with a ctx flag: a flag travels to every write on
that ctx. `AuthorizeUpdate` runs the read gate first, as the writes do, so a
row the caller cannot read answers not found rather than 403.

`TestAuthorizeAndAuditFollowsReadGate` scans this package and fails when a
function calls `authorizeAndAudit` or `ACL.AuthorizeWrite` with no read gate
(`requireReadableRow`, `visibleEndpoint`, `lookupSource`) before it. A helper
whose caller gates the row goes on `callerGates` with a reason naming that
caller, and the scan then checks every caller of the helper in turn. A
function that needs no gate at all (a create) goes on `noReadGateNeeded`. A
gate called with a nil or empty family literal fails the test too.

### PatchEntity ordering is load-bearing

```text
read (raw) → read gate → IsLocked guard → authorize → field gate → merge → updateCore
```

- The **read comes first** because `acl.EntitySubject` needs the entity's
  real type and the caller supplied only an id. Same shape as `DeleteEntity`.
- The **read gate comes next**: a row the caller cannot read is refused as
  not found, before any check that could confirm it exists. Every write to
  an existing row (update, patch, delete, soft delete, rename, version tag,
  copy source and target, and both endpoints of a relation write) follows
  this rule. A relation's source is gated before the ACL check
  (`lookupSource`), so a hidden source reaches the ACL as a missing one.
  Handles without a face gate (`NopACL`, `bypass_acl`, cascades) skip it;
  see `faceGateOf`.
- The **field gate runs strictly after authorization**. Field verdicts are
  value-dependent, so consulting them for an unauthorized caller would leak
  both entity existence and stored property values through the
  allow-vs-deny difference. (Naming the *rule* in a denial is fine — config
  is not a secret. The leak is about data.)
- `Deps.FieldGate` is **required**, with `AllowAllFieldGate{}` as the named
  opt-out for operator-trust-boundary surfaces like the CLI. A nil gate is
  rejected at `New` rather than silently permitting everything.
- The gate constrains **caller-authored** changes only. Automation-derived
  properties are system writes and are deliberately not gated, or a user who
  cannot author `status` could never trigger an automation that sets it.
- On a `FieldGated` handle the same gate asks the `relations:` rules for
  every edge the caller adds or removes (`relation_op_gate.go`). A new write
  that adds or removes a caller's edge calls `checkRelationCreate` or
  `checkRelationRemove` after the ACL and the read gate of both ends. Cascade
  deletes, scope clears and type conversions do not ask, on purpose.
- **Elevation is total**: `bypass_acl` skips the field gate as well as the
  row ACL, and `recordACLBypass` still fires. A half-elevated handle that
  silently drops some property writes is the confusing contract the
  elevated-read seam exists to avoid.

## Audit log

Every successful entity/relation create/update/delete/rename is audited. On
the filesystem build the record is a JSONL line under
`.rela/audit/YYYY-MM-DD.jsonl`; on postgres and sqlite it is a row in the
database log. See `docs/audit-log.md` for the user-facing reference. Rules
for new code:

- **New write paths inherit audit automatically.** Any code calling
  `Manager.{Create,Update,Patch,Delete,Rename}{Entity,Relation}` produces a
  record without further wiring. Do not bypass Manager. Note this is a
  property of the shared pipeline, not of the method name: `PatchEntity`
  audits because it routes through `updateCore`. A new entry point that
  reimplements the pipeline instead of calling the shared core would NOT
  inherit audit — that is the thing to check in review.
- **New entry-point binaries stamp Principal at startup**, once:
  `ctx = principal.With(ctx, principal.Principal{User: principal.SystemUser(), Tool: principal.ToolXxx})`.
  Use a `principal.ToolCLI`/`ToolMCP`/`ToolDataEntry`/`ToolScheduler`/
  `ToolDesktop` constant — string literals won't surface typos until the
  entry-point smoke test catches them.
- **Engine-initiated paths stamp `triggered_by`.** Scheduler tasks wrap the
  per-task ctx with `audit.WithTriggeredBy(ctx, "schedule:"+task.Name)`; the
  autocascade runner does the analogous thing for cascades. Direct user
  actions leave `triggered_by` empty.
- **Lua bindings do not expose audit *rewrite* primitives.** A Lua script
  must not be able to change the Principal or triggered_by a write is
  attributed as — attribution always derives from the caller's context
  inside the write bindings, never from anything the script controls.
  Do not register `rela.audit`, `rela.audit.with_principal`, or
  `rela.audit.with_triggered_by` on the runtime — those would be rewrite
  vectors. Guarded by `internal/lua/audit_spoofing_test.go`.

  `rela.principal` **is** exposed (TKT-5U6NRR) — but **read-only**: a frozen
  `{user, tool}` table (`__newindex` raises, `__metatable` locked) read from
  the request context. It only *reads* the acting identity (so write-path
  automations can attribute relations like `created-by` to the real
  submitter); it is not a rewrite hook, and the write bindings ignore it
  entirely. Reading the identity cannot forge attribution, so it does not
  weaken the spoofing defense — the test pins both the read-only contract and
  the can't-forge invariant. Do not add a *setter* or any path from a
  script-controlled value into audit attribution.
- **A write's audit record goes on the write's own store view.** On
  postgres and sqlite the sink is a `TxAudit`: the record is appended in the
  write's transaction, and an append error fails and rolls back the write
  (DEC-U78WD7Y). A new write path opens its transaction with `auditTx` and
  emits through `emitWrite(ctx, deps, view, rec)` inside the closure, never
  after the commit. `auditTx` also holds a best-effort sink's records until
  the commit, so a rolled-back write is never recorded. Records that
  describe no stored write (`denied-write`, `acl-bypass`, version tags) stay
  on `Audit.Record`.
- **Constructor takes `Audit` as a required collaborator.**
  `entitymanager.Deps.Audit` and `appbuild.New` reject nil. Tests use
  `audit.Nop{}` (explicit opt-out) or `audit.NewMemory()` when asserting.

## Authorization (ACL)

The ACL is a required collaborator via `Deps.ACL`; structured 403s surface
in `internal/httpapi`. Three production implementations live in
`internal/acl`:

- `NopACL` — allow-all; default when no `acl.yaml` is present.
- `ReadOnlyACL` — deny-all; wired via `rela-server --read-only`.
- `Declarative` — policy-driven, composed with a `Policy` from `acl.yaml`.

Consumer-side interface rule: code calling into the ACL declares the
narrowest contract it needs at the call site, not `acl.ACL` in full.
`entitymanager` is the exception — it owns the constructor field so the
wiring boundary is explicit.

- **Don't run user-supplied Lua on the read path.** ACL gates and filters
  evaluate against declarative policy (`acl.yaml`) and the graph; Lua
  participates only at *write time* via the automation engine. Per-row Lua
  on reads is the perf cliff every comparable system regrets — see
  `.ignored/acl-design.md`.

  **What this rule is about: unbounded, hot paths — list/collection reads
  where a predicate runs once per row across hundreds of entities. That is
  the perf cliff.** It is NOT a blanket ban on ever evaluating a predicate
  during a read. A *bounded, on-demand* evaluation — e.g. resolving the
  performable state-machine transitions for one field on the one entity a
  user is viewing (O(out-edges), single entity) — is consistent with the
  rule's intent, not a violation of it. When in doubt, ask: does this scale
  with the size of a result set (banned) or is it a fixed, single-subject
  computation the caller explicitly requested (fine)? Don't cite this rule to
  block the latter.

## Planning a changeset op

`Changesets.Plan` (`changeset_plan.go`) checks a proposed write as its proposer
and writes nothing. It runs on a copy of the manager whose store refuses
writes, and it asks `acl.DecideProposal` instead of `AuthorizeWrite`. Only that
copy may ask it; `TestProposalDecisionCallers` pins the files that do.

- The caller records a refusal as `denied-write` and limits the rate of calls.
  `Plan` does neither.
- The `relations:` rules of a proposed edge are the ones a `FieldGated` write
  asks (`judgeRelationOp`). `edgeSources` judges the source with the rows and
  values of the earlier ops. A row they create counts as hidden unless the
  proposer reads every row of its type and face, so a role with a conditional
  read can be refused an edge that a live write after the create would allow.
  Do not add a second relation gate to the planner.
- A new check in an ordinary write belongs in `Plan` too, unless it is in the
  next list.
- Only the apply checks these, because they depend on several ops, or on what
  a hook or an automation does: refusals by before-save hooks; the soft
  findings that strict validation refuses, which Plan returns as warnings; relation rules, bounds, scopes and ownership;
  `enforce: write` rules; channel delete guards; a delete that takes along an
  entity a later op names. A condition that reads stored relations does not
  see the earlier ops, and neither does the check on stored unique values.
  Whether the proposer may read or write a stored row is judged on its stored
  values, and a row ref on the stored faces of its source.
- A refusal and a warning of `Plan` must not say more about hidden data than the
  ordinary write does. So every delete gets the same warning. The caller refuses
  a delete without cascade when `PlannedOp.TakesRelations` is set.
- The caller leaves out the earlier ops on a row that the proposer cannot read
  now, except on rows that the changeset itself creates; `Changesets.Readable`
  says which. `Plan` answers from the earlier ops before it asks the gate, so
  such an op would tell a hidden row from a deleted one. For the same reason
  `ChangeOp.AddsFace` marks a create of another face of a stored entity only
  when the proposer can read that entity.
- The apply must ask the `relations:` rules again. An edge can be allowed only
  because an earlier op patches its source, and `Needs` lists creates, not
  patches.
- Only ids that rela generated are reserved. A proposer must not be able to
  move the numbering of live creates by choosing an id.

## Applying a changeset

`Changesets.Apply` (`changeset_apply.go`) writes the ops that a reviewer
accepted, as that reviewer, in one store transaction. The caller passes all ops
of the changeset with their state, and a `Record` callback that stores the
outcomes in the same transaction. The steps run in this order:

1. **fold** (`changeset_fold.go`): merge the ops per row, on op data only. Each op must
   build on the value of the selected op before it. So a change that the
   reviewer left out or edited never comes back through a later one. Step 2
   compares the first patch of a created row with what the create gives.
2. **judge** (`changeset_judge.go`, `changeset_deletes.go`): every check of who
   the reviewer is and what is stored. No hook runs before all of them pass. Only
   the rights of relation triggers are decided later, in step 4, because they need
   the created rows. Stored
   values are compared with the proposed base only after the gates, and a
   conflict names the property, never a value.
3. **prepareWrites** (`changeset_write.go`): hooks, automations that set values, and
   validation. The channel guards go last, and every later failure undoes them.
4. **storeAll**: one `auditTx` with a time limit. It first compares
   the judged rows, relations and deletes with the transaction's state. A difference judges the
   selection again, once.
5. **followUp** (`changeset_followup.go`): versions, aliases, cascades, relations from
   references in rows, and queued functions. These are not in the transaction. A
   failure is logged. For a create or update it also shows as a code on the
   outcome.

Rules for changes here:

- A new check in an ordinary write belongs in step 2 when it asks about the
  reviewer, and in step 4 when it counts relations or several rows.
- Every write needs its own ctx from `applyRun.as`, because the proposal on it
  names the reviewer who edited that op.
- Bounds, scopes, ownership and relation rules are judged over all relations and
  updated rows together, before the first of them is written.
- Step 2 asks the `relations:` rules of every relate and unrelate again
  (`applyRun.edgeSources`). It judges the source as the selection writes it:
  the candidate of a create, the updated row of a patch. So a patch in the
  selection can allow an edge, or refuse it, whatever its place in the order.
  Row refs are judged by the manager's own gate.
- Step 4 marks its ctx with `store.ContextReadsView` where a rule must see the
  selection. The ACL graph and the `related(...)` binder then read the open
  transaction. A trigger on a stored row stays unmarked, as on an ordinary
  relation write. A new reader that a condition uses must be wired through
  `store.ReadsView` too.
- A relation in the selection neither grants nor takes away a right that the
  selection needs. The gates of step 2 read the state from before the
  transaction. `judgedGuard` and `triggerWrites` (`changeset_decided.go`) do the
  same for what step 4 still asks: the permission of a transition, and the right
  of a trigger to write a row. That is decided per row, because a selection can
  create one face of an entity whose other face is stored. A `when:` condition
  does see the selection. A store that cannot roll back has no separate earlier
  state, so there a trigger is judged on the current one.
- A relation that goes only because another one changes (`on_change: clear`)
  must be listed in `ApplyRequest.Clears` when the reviewer can see it.
  Otherwise the apply fails with a `ClearsError`. One that the reviewer cannot
  see is deleted as on an ordinary write. Each relation that can have such an
  effect gets the same warning, so it does not tell whether one was there.
- Versions are recorded from the rows as they are at the end of the transaction
  (`readFinal`), so they include what a trigger wrote.
- Report a refusal through `refuseRow`, which names the ops that hold the
  refused value. Do not refuse every op on the row.
- A store that cannot roll back keeps what was written before a failure.
  `ApplyError.Written` names the ops that stayed as a whole.
- CI runs the tests named `TestApply_` on SQLite and Postgres too.

### Check and resolutions (TKT-1D3WNR8)

- `Changesets.Check` runs fold and judge of a selection on a handle that
  records nothing and cannot write, under an affordance probe. A refusal is a
  `conflict` in the report, never an audit record.
- `judgeValues` (`changeset_values.go`) decides the state of every property and
  of the body; `keepChanges` refuses what it calls a conflict. Both Check and
  Apply use it, so they cannot disagree.
- A property or body the reviewer cannot read (`fieldReadGate.HiddenFields`) is
  a conflict before any comparison. A field gate without that method hides
  every field. Never compare a hidden value, or report it as `already`.
- `RowCheck.Version` is `canonical.EntityETag` without edges and without hidden
  properties. The raw `store.VersionOf` goes only into `Resolution.Version`,
  through `CheckResolution`, and never leaves the server.
- A resolution counts only while the row is at its version, so any later write
  to the row voids it. Only the first selected op of a chain carries the
  resolutions that count; a hunk resolution counts only when one selected op
  changes the body.

See `docs/server-security.md` (schema reference), `.ignored/acl-design.md` (design
rationale, four-layer model: users → groups → roles → local roles), and
`docs/audit-log.md` (the `denied-write` audit op).
