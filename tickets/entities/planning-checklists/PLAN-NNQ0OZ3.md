---
id: PLAN-NNQ0OZ3
type: planning-checklist
title: 'Planning: Field restrictions on a face should also protect the body text'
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

In scope:
- A reserved pseudo-field `_content` names the markdown body in an `acl.yaml` `fields:` block (bare `type` or `type@face` key).
- On an **update**, a role with a `fields:` block that applies to the row may change the body only if the block lists `_content` (with an optional `when:`). A role without a `fields:` block keeps changing the body whenever it may update the row. Roles combine by union, as for properties.
- Enforced on every caller-authored update path: data-entry PATCH, history restore onto a live row, accepting a comment suggestion (HTTP and MCP), merge-conflict resolution, CalDAV updates, and the field-gated entity manager (MCP on rela-server, scheduled Lua, flow outputs). The manager also asks on every grant write (`UpdateGrant.PatchEntity`), judged against the row each attempt reads.
- A write that sends the unchanged body is not a body change and is not refused (form saves resend the body).
- `_fields._content: {writable: false}` on the wire, so the SPA can lock the body editor (rela-deck).
- `_content` becomes a reserved property name in the schema.

Out of scope:
- Create. A `fields:` block does not limit the body on create (the ticket is about changing an existing face; templates fill the body on create).
- `visible:` / `options:` for the body. The body is not field-redacted (docs/acl-security.md).
- Operator surfaces that already bypass field grants (CLI, stdio MCP, triggers, `_actions`, `allow_acl_bypass`).
- Flow edit ceilings for the body (the ceiling never withholds `_content`).
- Conversions (they create a new record) and declared copies such as promote/adopt (`fields: all`), which replace the body by design under the copy's own guard.

**Acceptance Criteria:**
1. A role whose only update grant on `document@published` comes with `fields: {document@published: [{field: signed_pdf}]}` gets 403 `field-affordance:read-only:_content` when it PATCHes a new body on the published face, and the body is unchanged.
2. The same role may PATCH `signed_pdf` on the published face, also when the PATCH resends the unchanged body.
3. Listing `- field: _content` in the block lets the role change the body.
4. A role with no `fields:` block for the type changes the body as before.
5. The same refusal holds through the field-gated entity manager (MCP update_entity on rela-server, scheduled Lua) and through history restore.
6. The entity GET carries `_fields._content.writable=false` for the restricted role, and the rela-deck body editor is read-only then.
7. `acl.yaml` accepts `_content` in a `fields:` block, refuses it in `visible:` and `options:`; a schema property named `_content` is refused.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small extension of an existing mechanism)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal ACL rule)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal ACL rule)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- Field verdicts: `internal/affordances/resolver.go` `fieldVerdicts` (closed-world `fields:` blocks, role union, `type@face` keys via `parseBlockKey`).
- Field check: `affordances.CheckFieldWrite` (`internal/affordances/fieldwrite.go`), wrapped by `WriteGate` and by httpapi `checkFieldWrite`.
- Content-only writes skip the gate today: `WriteGate.check` returns early ("a content-only write names no property"), `PatchEntity` passes only properties, httpapi PATCH passes only properties.
- System pseudo-names already start with `_` (`_title`, `_fields`, `_order_out`).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
1. `acl.ContentField = "_content"`.
2. Resolver: on the update verdict, the writable universe is the declared properties plus `_content`. A `fields:` block that does not list `_content` therefore denies it; a block-less role that may update allows it. `validateField` accepts `_content` for `fields:` only.
3. `affordances.CheckContentWrite(v FieldVerdicts) *FieldWriteError` refuses when `v.Writable["_content"] == false`, rule `field-affordance:read-only`, path `_content`, with the deny attribution.
4. `WriteGate.CheckContentWrite(ctx, e)`; the entitymanager `FieldWriteGate` interface gains the method (AllowAll + test fakes). `PatchEntity` on a field-gated handle calls it when `p.Content` differs from the stored body, and records the denial like a property denial.
5. httpapi: PATCH and history restore check `_content` when the new body differs from the row's body, through the same shared function.
6. Schema: reserve `_content` in `metamodel.ReservedPropertyNames`.
7. rela-deck: body editor read-only when `_fields._content.writable === false`.
8. Docs: acl-security.md field-write section and GUIDE-acl-overview face block section, with an Upgrading note.

**Alternatives rejected:**
- Putting `_content` in the property `set` map: a caller could then send a property named `_content` and have it written as a property once allowed. A separate check keeps the caller's property map and the body apart.
- A separate `content:` key in acl.yaml: a second closed-world mechanism beside `fields:`, and it would not combine by the existing role union.
- Making the body read-only whenever the face has any `fields:` block, without an opt-in: the ticket asks for an explicit allowance.

**Files to modify:** internal/acl (constant),
internal/affordances/{resolver.go,validate.go,fieldwrite.go},
internal/entitymanager/manager.go (+ test fakes),
internal/httpapi/{write_handler.go,history_restore.go,affordances.go},
internal/metamodel/types.go, docs/acl-security.md, docs-project
GUIDE-acl-overview; rela-deck frontend EntityDetail body editor.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- PATCH/MCP/Lua body: compared with the stored body; any difference is a body write and is judged.
- acl.yaml: `_content` allowed only in `fields:`; unknown names still fail loading.
- Caller property named `_content`: still refused as an undeclared field (not reinterpreted as the body), and the schema cannot declare it.

**Security-Sensitive Operations (threat model):**
- Threat: a role limited to some fields on an adopted face rewrites the adopted text (tampering, integrity of a published record). Mitigation: the check above on every caller-authored update path.
- Threat: bypass through another path. Inventory after design review: PATCH, restore, LLM apply (grant writes, manager-checked); comment accept (pre-check + gated patcher); conflict resolution (body check per side); CalDAV (gated patcher); MCP/Lua/flow outputs (field-gated manager). Copy promote and conversions are out of scope with reasons. UpdateEntity is called only by cli/restore (operator).
- Threat: race between check and write. The body verdict depends only on roles and the row's properties (`when:`), same as property checks today; no new TOCTOU class.
- Information disclosure: the refusal names `_content` and the rule only; config names are not secret.
- Fail-closed: no identity → every field including `_content` denied (existing `denyAllFields`); needs `_content` in that deny set too.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
- AC1-4: affordances table tests on `FieldVerdicts` + `CheckContentWrite` (faced block, bare block, listed `_content`, block-less role, union of a restricted and an unrestricted role); httpapi PATCH integration test on a faced type.
- AC5: entitymanager `PatchEntity` on a gated handle with the policy-backed gate (appbuild fieldgate test); history restore test.
- AC6: `_fields` wire test; rela-deck unit test for the editor lock.
- AC7: resolver load tests; metamodel reserved-name test.

**Edge Cases:**
- Body unchanged but sent → allowed. Empty body set over non-empty → refused. `when:` on the `_content` grant → applies per row. Draft face without a block → body editable. No identity → refused.

**Negative Tests:**
- `_content` in `visible:`/`options:` → load error. Property `_content` in a PATCH → refused as hidden.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Behaviour change: existing policies with `fields:` blocks lose body edits for those roles. Mitigation: Upgrading note naming the fix (`- field: _content`).
- A missed update path. Mitigation: path inventory in the threat model, tests per path.

Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/acl-security.md (field write grants),
docs-project GUIDE-acl-overview (field block for one face), Upgrading note.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-88Q4NHZ (critical, addressed), RR-DF947FI,
RR-Q0Y0671 (significant, addressed), RR-LDV72GE (significant, wont-fix: promote
is the intended way to change adopted text), RR-HMN119Z, RR-WN0C06P, RR-YNCUIJ7
(minor, addressed), RR-4TROJO3 (nit, deferred).
