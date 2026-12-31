---
id: PLAN-HCVHIEZ
type: planning-checklist
title: 'Planning: HTTP API for changesets'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
<!-- Document explicitly what IS and IS NOT in scope -->

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. ...

## Research

- [x] ~~Run `/research`~~ (N/A: RES-AYRDB5E already covers proposal mode)
- [x] ~~Searched for existing libraries~~ (N/A: routes over existing rela services)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Reference implementations~~ (N/A: covered by RES-AYRDB5E)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** <!-- Link RES-xxxx if created, or N/A for small changes -->

**Existing Solutions:**
<!-- Document what you found:
- Libraries considered (with pros/cons, why chosen or rejected)
- Similar patterns in codebase (file:line references)
- Reference implementations that inspired the approach
- Relevant concepts from rela-docs or rela-issues-and-design-tickets
-->

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
<!-- Document the approach with enough detail that implementation is mechanical -->

**Files to modify:**
<!-- List specific files that will change -->

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
<!-- For each input: source, validation approach, what happens on invalid input -->

**Security-Sensitive Operations:**
<!-- List operations and how they're protected -->

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
<!-- Map each acceptance criterion to how it will be tested -->

**Edge Cases:**
<!-- List specific edge cases and expected behavior. Consider:
- Empty/null/missing values
- Boundary values (0, -1, MAX_INT)
- Special characters, unicode, null bytes
- Concurrent access
- Resource exhaustion
-->

**Negative Tests:**
<!-- What should fail? How should it fail? -->

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (m after the split)

**Risks:**
<!-- List risks and how they will be mitigated -->

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
<!-- Which docs need updating? Check all that apply:
- [x] ~~docs/metamodel.md~~ (N/A: no schema change in this ticket)
- [x] docs/cli-reference.md - `export --all` lists changesets
- [x] ~~docs/data-entry.md~~ (N/A: no UI; TKT-31MK2KR)
- [x] ~~AGENTS.md~~ (N/A: no new convention)
- [x] ~~README.md~~ (N/A: no project-level change)
- [x] ~~N/A~~ (user-facing docs: API reference, export, acl-security)
-->

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** <!-- List review-response IDs, e.g., RR-xxxx -->

## Design

The full design for all three tickets is below; this ticket builds sections 0, 1 (list and show), 2, 6 and 8.

# TKT-45J3MAF: HTTP API for changesets, design and threat model

Scope: the reviewer and proposer routes for changesets, turning the
changeset store on in production, and the push to a reviewer pile on
submit. It builds on TKT-OS513VI, TKT-A00VEE0, TKT-VZWBK1G, TKT-7RBD1HO,
TKT-K5NDTA8 and TKT-1D3WNR8 (DEC-IVGE7QW, RES-AYRDB5E).

## 0. Shape

- The logic lives in `internal/proposer`, as methods of the existing
  `Reviewer` (it already holds `Resolve`): `List`, `View`, `Check`,
  `PreviewDelete`, `Edit`, `Accept`, `Reject`, `Close`. So MCP and the
  CLI cannot skip a check that only the HTTP handler does. httpapi is
  a thin transport over it.
- `Reviewer` returns its own types (`ReviewView`, `ReviewOp`, ...),
  never `proposals.Op` or `proposals.Resolution`. httpapi maps them to
  `pkg/apiwire/v1/changesets.go`. Neither layer has a field for
  `BaseVersion`, `Resolution.Version`, `ClaimHash` or `UserKey`.
- Each consumer declares only the interfaces it needs:
  `reviewStore` (Get, List, ClaimOps, ReleaseOps, RejectOps, EditOp,
  ResolveOp), `changeApplier` (Apply, Check, PreviewDelete,
  CheckResolution), `rowViews` (ResolveHeadersErr, HiddenProperties in
  batch), `triggerIndex` (triggers per type and event). The wiring site
  supplies them.
- Every handler calls `a.State()` once. The proposal store, the
  `Changesets` handle and the readers come from that same generation.
- Routes sit under `/api/v1/_changesets`, with one dispatcher like
  `pilesHandler`. Without a store they answer a JSON 404.

## 1. Routes

| Method, path | Who | Success | Notes |
|---|---|---|---|
| GET `/_changesets?status=&entity=&after=` | reviewer | 200 `ChangesetList` | inbox, one page |
| GET `/_changesets?mine=true&after=` | proposer | 200 `ChangesetList` | own changesets, by user key |
| GET `/_changesets/{id}` | reviewer or proposer | 200 `Changeset` | reviewer view or proposer view |
| POST `/_changesets/{id}/_check` | reviewer | 200 `ChangesetCheck` | `Changesets.Check` plus row validators |
| GET `/_changesets/{id}/ops/{seq}/delete-preview` | reviewer | 200 `DeletePreview` | rate limited |
| PATCH `/_changesets/{id}/ops/{seq}` | reviewer | 200 `Changeset` | `EditOp` |
| POST `/_changesets/{id}/ops/{seq}/_resolve` | reviewer | 204 | `Reviewer.Resolve` |
| POST `/_changesets/{id}/_accept` | reviewer | 200 `AcceptResult` | see section 3 |
| POST `/_changesets/{id}/_reject` | reviewer | 200 `Changeset` | named ops |
| POST `/_changesets/{id}/_close` | reviewer | 200 `CloseResult` | every undecided op |

### Wire types (own types only)

- `ChangesetSummary{id, source, model, note, proposer{user, tool},
  status, created, updated, expires, revision, counts{pending,
  accepted, rejected, stale}, reviewable, hidden}`. `reviewable` and
  `hidden` appear only in the reviewer view.
- `Changeset{summary..., ops: []ChangesetOp, hidden_ops: n}`.
- `ChangesetOp{seq, kind, type, target{id, face, address},
  relation{type, from, to, values}, values: []OpValue, body: OpBody,
  warnings, state, edited_by, resolved: []OpResolution, automations:
  []AutomationWarning, seen}`.
- `OpValue{property, base, proposed, unset, redacted}`. When
  `redacted` is true, `base` and `proposed` are absent.
- `OpBody{base, proposed, redacted}`. Hunks come from `_check`.
- `OpResolution{property, hunk, choice, by, at}`. It has no version.
- `ChangesetCheck{ops: [{seq, outcome, rows: [{address, validator,
  properties: [{property, state}], body{state, hunks}}]}]}`. The
  validator is `RowCheck.Version`, the caller-view
  `canonical.EntityETag` without edges.
- `AcceptRequest{revision, ops: [{seq, seen, take_along}], clears:
  [{type, from, from_face, to}]}`.
- `AcceptResult{outcomes: [{seq, outcome, warnings,
  automation_warnings, follow_up}], changeset: ChangesetSummary}`.
- `EditRequest{values: [{property, proposed, unset}], body?}`,
  `ResolveRequest{revision, property, hunk, choice, validator}`,
  `RejectRequest{ops: [seq]}`, `CloseResult{rejected: n}`.

The proposer view is the `Describe` shape. It has kinds, types,
property names and states, but no values. An entity the proposer
cannot read now shows as `(not available)` with no state.

### Error classes

| Status | code | When |
|---|---|---|
| 400 | `invalid_request` | malformed body, duplicate seqs, more than `MaxOps` |
| 403 | `proposal_mode` | caller is in proposal mode; body is `writemode.Reason` |
| 403 | `permission_required` | collection route without `proposals:review`; names it |
| 403 | `forbidden` | ACL refuses an op; the manager already wrote `denied-write` |
| 403 | `values_hidden` | edit or accept of an op with a redacted value |
| 404 | `not_found` | changeset or op missing, expired, hidden, erased, or not yours |
| 409 | `changeset_changed` | claim lost, op not pending, revision moved |
| 409 | `seen_changed` | digest differs after `ClaimOps`; lists the seqs |
| 409 | `conflict` | `ChangeConflictError`; names the property, never a value |
| 409 | `clears_required` | `ClearsError`; lists the visible relations |
| 422 | `op_refused` | `ApplyError`; one entry per op, no values |
| 429 | `rate_limited` | check, preview or accept over budget; Retry-After |
| 503 | `apply_timeout` | the apply's time limit |

`proposal_mode` is answered twice. The global `refuseLiveWrites`
middleware already refuses every non-read method and records the
attempt. Each `Reviewer` method also calls `writemode.Refuse` first,
and `PreviewDelete` and `Apply` refuse on their own too. So the GET
preview route and any future transport are covered. The test calls
the handler without the middleware.

## 2. Reviewer visibility

**Who is a reviewer.** Recommendation: a new global named permission,
`acl.PermProposalsReview = "proposals:review"`, in the
`PermHistoryRead` family (open question 1). The permission check is
a closed switch on the ACL type. NopACL grants it, which keeps the
behaviour from before the ACL. ReadOnlyACL grants reads and refuses
reject, close, edit, resolve and accept. Declarative asks the policy.
The switch never consults the read gate, because its
`HoldsPermission` fails open (the RR-CWWJGW shape).

**Which changesets.** Reviewers see `submitted`, `stale`, `accepted`,
`rejected` and `partial`. `open` and `withdrawn` belong to the
proposer only, and another caller gets 404 for them.

**Which ops.** A reviewer sees an op when:
- create: the reviewer may create that type and face
  (`acl.RolesOnNewRow`, a policy check with no I/O);
- patch or delete: the target row is readable;
- relate or unrelate: both ends are readable.

An erased end is never readable. An own create counts as readable
through the create rule. Every other op adds to `hidden_ops`. Hidden,
erased and missing ops answer the same way everywhere: they are left
out of `ops`, counted in `hidden_ops`, and selecting one gives 404
`not_found`.

**Field redaction.** The same `visible:` and `redact:` rules as a read
of the target apply. They come through the wiring's
`visibility.FieldRedactor.HiddenProperties`, never a new redaction
call.
- patch: a property counts as hidden when it is hidden on the stored
  row OR on the candidate row (stored row plus the proposed values).
  This fails closed when a `when:` reads a value the op changes. The
  body counts as a property (`bodyKey`).
- create: judged on the candidate row.
- relation values: shown when both ends are readable, as on a
  relation read.

A hidden value is served as `{property, redacted: true}`. Its name is
not a secret. Its base and proposed values are absent.

**Cost.** No per-row lookups.
- The store gets `Summary.Ops []OpHead{Seq, Kind, Type, State, Ends
  []End}`. It is written with the existing `summary` column, so
  `List` returns it in the same single query. The store was never on
  in production, so no backfill is needed. A data migration
  re-summarizes the rows of development databases, and is idempotent.
- A list page costs one `List`, one `ResolveHeadersErr` batch for every
  `Lookup` on the page, and policy calls for creates.
- Show costs one `Get`, one header batch, one `GetEntities` batch for
  the patch targets (for redaction verdicts), and one relation batch
  for unrelates.
- Budget tests use `storetest.Counting`: list calls stay the same at
  10 and 50 changesets, and show calls stay the same at 10 and 200
  ops. `AssertScaleFree` covers stores of 100 and 1,000 entities.
- `?entity=ID` runs the id through the read gate first. An unreadable
  id gives an empty page, the same as an id that does not exist.

**Proposer list.** `proposals.Filter` gets a `UserKey` field. The
`user_key` column exists since migration 0060. This lets a person see
what all their clients proposed.

## 3. Accept, end to end

`Reviewer.Accept(ctx, AcceptRequest)`:

1. `writemode.Refuse`. Then the review permission (403 naming it). Then
   the per-principal rate limit, using the existing `proposer.Limiter`
   on a separate key, shared across reassemblies.
2. `Get`. Not found, expired, or a status the reviewer may not see
   gives 404. Every selected seq must be a visible op, otherwise 404
   naming the seq. An op with a redacted value gives 403
   `values_hidden`.
3. `ClaimOps(id, Claim{Seqs, By: reviewer, Token: 32 random bytes,
   Until: now + 5 min})`. `ErrConflict` gives 409. The token stays in
   memory and only its hash is stored.
4. Seen digest. The digest is computed on the changeset that
   `ClaimOps` returned, with a fresh batch read of the rows, the same
   redaction and the same snapshot. Its value is SHA-256 over the
   canonical JSON of the reviewer's `ChangesetOp` minus `seen`, plus
   the changeset id. For an unrelate it adds the visible properties
   of the live relation to remove. It covers only what the reviewer
   could see, so it is no oracle on hidden values. On a mismatch:
   `ReleaseOps`, then 409 `seen_changed`.
5. `ops := ApplyOpsOf(cs, seqs)`. Each delete op gets the `take_along`
   digest from the request (`DeletePreview.Digest`).
6. `Changesets.Apply(ctx, ApplyRequest{Proposer: audit.Proposal{
   Changeset, Identity, User, Tool}, Ops, Clears, Record})`. `Record`
   maps `applied` and `already` to `accepted` and calls
   `joinProposals(view).CompleteOps(ctx, id, token, results, expires,
   now)`:
   - Postgres: `pgproposals.New(pgstore.TxHandleFor(view))`. Its
     `inTx` becomes a savepoint, on the apply's own connection. When
     `view` is not a transaction view, it errors and the apply rolls
     back, the same rule as `joinAuditFor`.
   - KV tiers (fs, memory, sqlite with the cache-dir KV): the store
     directly, last before commit. A commit failure after `Record`
     leaves the ops accepted without the write. That is accepted risk
     on these tiers (storage rule). It is logged with the changeset
     and seqs.
   A claim token that no longer matches makes `CompleteOps` return
   `ErrConflict`, and the whole apply rolls back.
7. On any error, `ReleaseOps(token)` runs on a cleanup ctx. Errors map
   per section 1.
   - On a store without rollback, the ops in `ApplyError.Written` are
     released too. A later accept of them reports `already` and
     records them.
   - A target found deleted is refused and stays pending. It is never
     marked stale where the proposer can see it.
8. Audit comes from the write path itself: every write carries
   `ProposedBy`, and refusals write `denied-write`.

**Clears.** `_check` and the accept answer report a `ClearsError` as
`clears_required` with the relations the reviewer can see. The client
sends the ones the reviewer agrees to in `clears`. Every relation that
could be cleared gets the same warning, which never tells whether a
hidden one goes too.

**Resolutions.** `ApplyOpsOf` carries them. `_resolve` calls the
existing `Reviewer.Resolve` with the validator taken from `_check`.
`_check` computes each row's validator again from its own batch read,
on the same snapshot. When that differs from `RowCheck.Version`, it
runs `Check` once more, and then answers 409 `changeset_changed`.

**Preview delete.** The route is GET, rate limited (429 with
Retry-After). An ACL refusal and a rate-limit refusal each write a
`denied-write` record whose summary carries the class
(`attempted preview-delete`). Not found gives the uniform 404 with no
record, the same as the live delete path.

**Automation warnings.** Each op in show and check lists
`automations: [{trigger, scripted, elevated}]` for the compiled
triggers that could fire for its type and event. `scripted` means the
trigger has a Lua action. `elevated` means `AllowACLBypass` or
`RunAs`. Conditions are not evaluated, so the list is the same
whatever the values are, and trigger names are config, not secrets.
The automations' own side effects already go through `jobs.Queue`
with deferral to the commit.

**Proposer self-accept (decided here).** It is allowed in live mode,
and Resolve follows the same rule. The proposal boundary is the
client, not the person. The main use is a person reviewing what their
own agent proposed. A principal in proposal mode can never accept,
because the refusal comes from its write mode. The audit record shows
`ProposedBy.User == Principal.User`. A required second reviewer can be
added later as an opt-in schema key.

## 4. Reject and close

- **Reject** names seqs. Each must be a visible op (otherwise the
  uniform 404). The reviewer needs `proposals:review`. Target write
  rights are not needed, because a reject writes nothing to the graph.
  Calls `RejectOps(id, seqs, by, expires, now)`, where `expires` is
  the decided retention that `CompleteOps` gets.
- **Close** is rejected for a principal in proposal mode. The right is
  checked on the changeset only (`proposals:review`), never on its
  targets. It rejects every undecided op, hidden and erased ones
  included, and answers `{rejected: n}`. That count is the same for
  hidden and erased ops, and it is the only way an erased op gets
  decided.
- **Audit.** New ops `reject-proposal` and `close-proposal`, recorded
  after the store write succeeds. Fields: `Principal`, `ProposedBy{
  Changeset, Identity, User, Tool}`, and a summary with the seqs and
  kinds only. No values, no targets. When the changeset id or the
  proposer identity is missing, the call is refused with no store
  write and an error log entry. Edits write `edit-proposal` the same
  way, with property names only.

## 5. Submission pushes to a reviewer pile (T3)

- A pile item is an entity ref today, and a changeset of creates only
  has no ref. So `piles.Item` gains `Changeset string`: an item is
  either a ref or a changeset. This means a kvpiles field and a
  pgpiles column with a migration. The pile read resolves a changeset
  item through `Reviewer.List` for the reader, so an item where the
  reader can review nothing is hidden, like a hidden entity.
- `Writer.Submit` enqueues `proposals.notify-reviewers` on
  `jobs.Queue` after the transition. It uses `RetryBounded` with the
  changeset id as idempotency key. The job runs under a reserved
  system identity (piles refuse writes from a proposal-mode ctx) and
  pushes by `Key` to a declared pile with read state, named by
  `proposals.review_pile` in schema.yaml.
- Recipients: the person behind the proposer, when there is one.
  Otherwise see open question 2.

## 6. Turning the store on

- **Per assembly.** `WithProposals(store)` stays as a test seam. Production
  uses `WithProposalsEnabled()`, and `assemble` picks the backend from
  the store, the way `pileBackend` does:
  - postgres: `pgproposals.New(pgstore.HandleFor(st))`, in the tenant
    schema, so each tenant has its own;
  - other builds: kvproposals over the cache-dir KV, with a filelock;
  - memory: a memory KV.
  The tenant host assembles each tenant on its own store, so tenants
  never share a store. Test: two tenants on one SharedBase cannot see
  each other's changesets or reserved ids.
- **Reuse on reload and Configure save.** `ForReassembly` shares the
  backend and the limiter, so the sqlite and memory Configure path
  already reuses them. The fs path (`configure_fs.go`
  `prepareServices`) calls Discover again. It passes
  `appbuild.WithProposalsFrom(old)` so the limiter and store carry
  over; the files are the same. Production entry points: rela-server
  (single and tenant), `rela mcp`, the scheduler, the desktop app.
- **ReservedIDs without a second connection.** The interface becomes
  `HighestReserved(ctx, st store.Store, prefix)`, and `generateID`
  passes `deps.Store`, which is the view inside a transaction. The
  Postgres adapter queries on `pgstore.TxHandleFor(st)` when it is
  set, and on the pool otherwise. Test: a pool with `MaxConns=1`, then
  a `CreateBatch` and a linked create of generated ids; both finish
  within a deadline. Without the change, that test hangs.
- **Remove `WithReservedIDs`.** It is in
  `internal/appbuild/appbuildtest/proposals.go`, not `export_test.go`.
  The appbuildtest fixture takes a proposal store through the
  production seam, so `ReservedIDs` comes from appbuild's own adapter.
  `internal/mcp/propose_test.go` moves to that seam.
- **Order.** The store goes on only after the stacked PRs for
  TKT-7RBD1HO and TKT-K5NDTA8 (429/443/447/526/534) merge.

## 7. Release constraint

Turning the store on with reads, propose, reject and close is safe in
any release: only an accepted write sets the proposal origin, and only
that origin is what an older binary can carry over wrongly.

Recommendation: hold the merge of the accept PR (T2) until a release
tag exists that contains the TKT-OS513VI merge commit. Record this as
a `depends-on` note on T2 and as a line in the PR description. If the
product owner needs accept in the same release as T1, the fallback is
the server flag `--proposals-accept` (default off) for exactly one
release, removed in the next one.

## 8. DPIA and export

- **DPIA.** A changeset copies entity content and names the proposer.
  It stays in the same database and tenant schema. Retention is
  bounded: 7 days open and 30 days waiting for review by default, both
  configurable; at most 7 days withdrawn or stale; never an expiry more
  than 366 days ahead. (Corrected after #638: this said "at most 7 days unreviewed".) Erasure
  follows entity deletes and purges (`EraseEntity`) and person
  erasure (`PurgeProposer`). There are no new recipients, and the
  audit records hold no content. The AI processing itself (`ai`
  capability) existed before this ticket.

  **CPO confirmation pending.** The original vendor DPIA assessment
  assumed a seven-day maximum for unreviewed content. Neither default
  enforces that limit across submission. Confirm whether the assessment
  still holds for the 30-day submitted default and longer configured
  lifetimes. If the assessment requires a seven-day maximum, revisit
  the defaults, configurable limits and expiry reset on submission.
  This documentation correction leaves retention behavior unchanged.
- **Export.** `rela export --all` gets a `changesets` list, left out
  when empty, like `records`. It holds every stored changeset, mapped
  to an export type without hashes, claims or user keys. It is not
  imported back.

## 9. Threat model

| Threat | Mitigation | Test |
|---|---|---|
| Reviewer reads a hidden field through base or proposed values | Redaction per op on the stored row and on the candidate row | a hidden field on a patch is served `redacted`, never its value |
| Reviewer learns a hidden or erased entity exists | Same 404 and the same count for hidden, erased and missing ops | answers are equal byte for byte across the three cases |
| A hash of hidden values leaks | Own wire types; `version` and `base_version` are never served | walk the JSON of every route: no `version`, `base_version`, `claim_hash` or `user_key` key |
| Digest acts as an oracle on hidden values | Digest covers only the reviewer's view | changing a hidden value leaves the digest the same |
| Accept applies something the reviewer did not see | Claim, then digest comparison, then a `take_along` digest | edit after the show, then accept: 409 `seen_changed` |
| Two reviewers apply the same op | `ClaimOps` all or none; `CompleteOps` checks the token in the transaction | concurrent accepts on Postgres: one wins, the other gets 409 and nothing is written |
| Claim lapses mid-apply | Token mismatch makes `Record` fail and the apply rolls back | fake clock past `Until`, takeover, first apply rolls back |
| Proposal-mode client accepts its own changes | Middleware, `writemode.Refuse` in `Reviewer`, `Apply` refuses | every decision route returns 403 `proposal_mode` with and without the middleware |
| Reviewer without rights edits or accepts | Manager ACL per op, `denied-write`; field gate at apply | a reader without update gets 403 and an audit row |
| Edit of a hidden value | `values_hidden` refusal; Check masks hidden values | PATCH on a redacted property gets 403 |
| Preview delete probes hidden relations | Rate limit, `denied-write`, visible-only preview with a fixed warning | budget exhausted gives 429 and a record |
| Flooding with accept or check | Per-principal limiter, `MaxOps`, apply time limit | a burst gets 429 |
| Close used to probe targets | Rights on the changeset only; count only | close with hidden and erased ops gives the same answer |
| One tenant sees another's changesets or ids | Backend per assembled store (tenant schema) | two-tenant test |
| ReservedIDs deadlocks the pool | Query on the transaction's handle | pool of one connection test |
| Old binary during rolling deploy | Accept PR waits for the OS513VI release | not testable; release check |
| Automation acts on AI content unseen | Scripted or elevated warnings per op | a trigger with a Lua action shows `scripted` |
| Injected bidi or markup in values | Served as data; the UI (TKT-31MK2KR) shows bidi controls | values round-trip as they were stored |
| Reject or close without attribution | Refused when the changeset id or proposer is missing | stub without identity: refused, no store write |

## 10. Tests and split

**Per backend.** New tests are named `TestChangesetAPI_*` so the
sqlite and postgres CI jobs pick them up through
`backendtest.Options`.
- memory and fs (kv): every route, uniform 404, redaction, JSON key
  walk, budget tests.
- sqlite (kv over the cache dir): accept and rollback behaviour, and
  `Record` last before commit.
- postgres: `Record` on the transaction (a lost claim rolls back),
  concurrent accepts, the `ReservedIDs` pool-of-one test, two-tenant
  isolation, migration of `summary` heads, and `List` with `UserKey`
  in the conformance suite.
- httpapi: the writemode route list test covers the new routes, and
  the denied-write records are checked.

**Size estimate.** About 7,000 lines including tests and docs, clearly
over 3,000, so I propose:

- **T1: store on and read routes, about 3,000 lines.**
  1. proposals: `Filter.UserKey`, `Summary.Ops` heads (kv, pg,
     conformance, migration).
  2. entitymanager and appbuild: `ReservedIDs` takes the store handle;
     pool-of-one test.
  3. appbuild: backend per assembly, reassembly and Configure reuse,
     remove `WithReservedIDs`.
  4. relaserver and cli: turn it on; tenant isolation test.
  5. apiwire and httpapi: list and show with visibility and
     redaction; budget and JSON-key tests.
  6. `export --all` changesets.
  7. docs: api-reference, export, acl-security.
- **T2: decisions, about 3,000 lines; merge after the OS513VI
  release.**
  1. acl: `proposals:review`.
  2. appbuild: `joinProposals` for `Record`.
  3. check and delete-preview with rate limit and denied-write.
  4. edit and resolve.
  5. accept.
  6. reject, close and the audit ops.
  7. automation warnings.
  8. docs.
- **T3: reviewer pile push, about 1,000 lines.** Changeset pile items
  and the submit job. It waits on open question 2.

## Open questions for the product owner

1. Is reviewing gated by the new `proposals:review` permission
   (recommended), or open to anyone with the row rights of an op?
   Without the permission, close has no right to check.
2. Who gets the reviewer-pile push for a changeset from a scheduled
   script, which has no person behind it? Recommendation: a list of
   person ids in schema.yaml (`proposals: reviewers:`), falling back
   to nobody, with a warning when the schema loads.

## Addendum after the design review (scope of TKT-45J3MAF)

Both design reviews found that the reviewer inbox would ship before its
permission gate. The reviewer list and show routes therefore move to
TKT-OBC57KU, together with the gate that Jeroen chooses (open question 1).
This ticket keeps only what no reviewer sees.

## Scope of this ticket

1. **Store on in every assembly.** `assemble` always picks the backend from
   the store, like `pileBackend`: pgproposals on the tenant schema
   (`pgstore.HandleFor`), kvproposals over the cache-dir KV, memory KV for
   the memory build. `WithProposals` stays as a test override only. The
   store and its limiter live on `Services` (like `pileStore`), not on
   `base.opts.seams`, and `ForReassembly` carries them from `prev`, so each
   tenant has its own store and limiter and a Configure save reuses them.
   This covers every entry point: rela-server (single and tenant), plain
   CLI commands, `rela mcp`, the scheduler, the desktop app and rela-docs,
   so keepers, reserved ids and renames work everywhere.
   Without a cache directory on a non-memory build, assembly refuses to
   start the proposal store and logs an error, instead of silently using
   memory and losing reserved ids on restart.
2. **ReservedIDs on the transaction's connection.** The interface becomes
   `HighestReserved(ctx, st store.Store, prefix)`. `generateID` and
   `withSiblings` pass the store view. The pg adapter uses
   `pgstore.TxHandleFor(st)` when set and refuses a handle whose schema
   differs from its own. Test: a pool of one connection, `CreateBatch`
   and a linked create of generated ids, finishing within a deadline.
3. **Remove `WithReservedIDs`** from `internal/appbuild/appbuildtest/proposals.go`
   and move its callers to the production seam.
4. **Structured warnings.** Store an op's validator warnings as
   `{code, path, detail}` now, while no stored data exists, so the
   reviewer routes can later serve only codes whose path is visible.
5. **Proposer routes.** `GET /api/v1/_changesets/mine` and
   `GET /api/v1/_changesets/mine/{id}` serve the proposer's own changesets.
   - Ownership is the existing `Writer.own` rule: same identity and source.
     No user-key widening; that would bypass a narrow client's ceiling.
   - Both routes read through `proposer.Writer` (`List`, `Describe`) so MCP
     and HTTP agree, and refuse a caller without identity.
   - The view is the `Describe` shape: kinds, types, property names and
     op states, no values. A target the caller cannot read now shows as
     not available with no state. Counts are one total; there are no
     per-state counts, so polling shows nothing about hidden targets.
   - A changeset that is not the caller's answers the uniform 404.
   - Own wire types; a test walks the JSON for `version`, `base_version`,
     `claim_hash` and `proposer_user` keys.
   - The routes are reads, so a proposal-mode client may use them: it is
     how an agent sees what it proposed.
6. **Export.** `rela export --all` adds a `changesets` list (left out when
   empty), mapped to an export type without hashes, claims or user keys.
   Docs say an export copies base values and proposer names outside the
   reach of later erasure, like records.
7. **Docs.** API reference for the two routes, export, and the privacy
   section of `docs/acl-security.md`; the outstanding DPIA question in section 8.

## Moved to TKT-OBC57KU

The reviewer list and show, op visibility (reuse `proposals.Ends` and
`readableRows`; a create that is not `Own` also needs the create rule; the
candidate row must be readable), the request world for header batches,
visible-only counts, leaving out changesets with no visible op, `?entity=`
over visible ops with a cursor on returned ids, `?status=` limited to
reviewer statuses, a page cap of 50 with deduplicated lookups, priming
traversals for redaction, pg summary heads computed in `Summarize` with a
summary-version column, and the proposer-and-reviewer view choice.

## Corrections to the design

- The 0060 column is `proposer_user`, not `user_key`.
- The body field is `acl.ContentField`; there is no `bodyKey`.
- CI selects whole packages, not test names; new postgres tests need their
  package in the postgres job.
