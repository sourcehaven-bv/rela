---
id: PLAN-RNKGHQO
type: planning-checklist
title: 'Planning: Notifications for watchers and assignees: relation recipients, comment trigger, relation-end notify, relation toggle'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In scope: (1) `notify.to` as a list of recipient specs, recipients are the
deduped union; (2) a `via:` spec without `property:` makes the reached person
entities the recipients; (3) on relation rules, `to: {end: source|target}` and
`about: target`; (4) a `commented: true` trigger event, pile outputs only; (5)
`relation_toggles:` in data-entry.yaml with an entity-page button; (6) docs in
docs-project, regenerated docs.

Out of scope: comment edit/resolve/delete events; mail or push delivery; firing
relation rules for relations written with a batch create, flow step, conversion
or copy; per-user mute; a new ACL condition restricting who may add another
person as a watcher.

**Acceptance Criteria:**
1. A status change notifies every person linked by the assignee path or the
watcher path, once each, not the writer. Test: autocascade + entitymanager
integration with two paths and an overlapping person.
2. A new comment (HTTP and MCP) notifies assignees and watchers except the
author; the pile item's actor is the author, reason `commented`. Test: httpapi
`/_comments` POST + MCP add_comment integration.
3. Creating a person -> task assignment relation puts the task on the
person's pile with reason `assigned` and the writer as actor; no item when the
person assigned themself. Test: entitymanager relation rule test; a form create
with the relation field also notifies.
4. The Follow button creates the watch relation to the current person,
shows pressed while it exists, removes it on the next click, and a 403 leaves
state unchanged with an error. Test: SPA unit test; httpapi config payload test;
manual run.
5. Misconfiguration fails at load: inverse name or wrong source type in a
relation rule, `end`/`about` outside a relation rule, `about: target` on a faced
target, a write output on a `commented` rule, a `via` path without property that
does not end on the person type, an invalid relation toggle. Test: table-driven
load tests.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: approach follows existing notify/pile toggle patterns; design review covered alternatives)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal engine extension)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: watcher model mirrors common issue trackers; no code reuse)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `notify` output: internal/flowcfg/triggers/notify.go, internal/autocascade/piles.go, internal/appbuild/notify_recipients.go.
- Relation rule dispatch: internal/entitymanager/relation_triggers.go.
- Declared piles with actor/reason/bump: internal/piles/service.go.
- Pile toggle button precedent: internal/dataentryconfig/piles.go `PileToggle`.
- Current person id for the SPA: `/_me` `person.id` (internal/httpapi/me_handler.go).
- Comments write path: internal/comments/service.go `Add`, built once in internal/appbuild/comments.go.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Full plan with config examples:
`.ignored/TKT-OQQ48UH-plan.md` (local).
- triggers/metamodel: `NotifyAction.To []NotifyTarget` (mapping or list in
YAML), `About`. Load checks per spec. New `EventCommentAdded` wired through
firingErrors, copyOnly, compile index, deleted exclusivity, rename re-run
exclusion. Relation rules: refuse inverse names and impossible source types.
- autocascade: union of recipient sources, dedupe, cap once, push `About`
ref or trigger ref with SkipSelf. New narrow entry that runs only pile outputs
(for the comment hook).
- appbuild: `Recipients` with empty property returns reached ids filtered by
the last hop type; wiring-time check that property-less paths end on
`user_entity_type`. Comment hook implementation that loads current state per
call.
- comments: `WithAddedHook` option, called after a successful add with the
Target only.
- dataentryconfig + httpapi: `relation_toggles` config, validation, served in
the config payload.
- SPA: relation toggle button in the entity header using `/_me` person id and
the relation create/delete API.

Alternatives rejected: a `side: target` key on `on:` that fires the whole rule
on the relation's target (changes `entity:`, `{{new.*}}`, `set` for a whole
rule; `about`/`end` are local to notify); calling the trigger engine from the
comment HTTP/MCP handlers (misses future callers); a `Manager.CommentAdded`
method (grows the write-path god object and couples comments to audit); pushing
every face for a faced target (duplicates, picks faces without author intent).

**Files to modify:** internal/metamodel (notify action types),
internal/flowcfg/triggers/{notify,parse,check,schemacheck,compile,engine,types}.go,
internal/autocascade/{piles,runner}.go,
internal/appbuild/{notify_recipients,comments,piles_bindings}.go,
internal/comments/service.go, internal/dataentryconfig/ (new
relation_toggles.go), internal/httpapi config payload, frontend entity header +
types + tests, docs-project flows/data-entry pages, regenerated docs/.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- flows.yaml / data-entry.yaml (operator config): validated at load against
the schema and ACL user type; invalid config refuses to load.
- Comment add (user input): already authorized by `comment:add`; the hook
receives only the target, never the body.
- Toggle click (user input): goes to existing relation endpoints; server ACL
decides.
- Configure editing API (user input): may now edit `notify.about`,
`notify.to.end`, `notify.to.[]` and `relation_toggles.**`. Every trigger edit
is judged against acl.yaml (a notify `via` of several hops is refused), and an
`end` whose item would be the recipient's own record is a load error.

**Output Paths:**
- `_config` serves `relation_toggles` with `stored_relation` and
`entity_is_source`. That is config, which is not secret (AGENTS.md).
- Pile items are read through the pile handler's per-recipient read gate.

**Security-Sensitive Operations:**
- Pushes into other users' piles: write-only, no count or existence returned,
SkipSelf, 200-recipient cap per action after union, logged without recipient
ids.
- Recipient discovery reads the raw store as system policy; each pile item is
gated by the recipient's own access on read (unchanged).
- Comment content never reaches a pile.
- Accepted risk: a user with `comment:add` can cause notification churn;
declared piles evict read items first; documented.
- Accepted risk: anyone allowed to write the watch relation can add another
person as watcher, as with assignees; documented.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria 1-5; each names its test.

**Edge Cases:**
- Same person on both paths: notified once.
- Writer is assignee and watcher: not notified.
- Comment on a face: hook reads that face's row.
- Entity deleted between comment add and hook: rule does not fire, logged.
- No person mapping: notify skipped with the existing warning.
- Toggle when `/_me` has no person: button hidden.
- Relation removed concurrently: toggle refetches state after a failed write.

**Negative Tests:** load errors listed in criterion 5; pile push failure does
not fail the comment add or the relation write.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Engine changes for a new event touch many switch points (M3 list used as a
checklist; schema golden tests catch drift).
- Comment add latency grows by one row read, one rule pass, a few pushes;
same cost class as notify on writes.
- Effort: xl.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- docs-project: flows (notify `to` list, `end`, `about`, `commented` event,
relation rule load checks), data-entry (`relation_toggles`), schema declared
piles (bump note), regenerated docs/.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** see the linked review-response entities (C1, C2,
S1-S4, M1-M3), all addressed in the plan.
