---
id: PLAN-7FWIM8P
type: planning-checklist
title: 'Planning: Change list says when the text of an entity changed'
started: "2026-12-22"
status: done
completed: "2026-12-22"
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the audit summary of an entity update, its reading in the change list, the `content_changed` field, docs. Out: the text of the change and its display in the web app.

**Acceptance Criteria:**

1. An update that changes the body says so in its summary, with or without properties.
2. `_changes` serves `content_changed: true` for it, and combined entries keep it.
3. An update of only hidden properties stays withheld, also with a save hook.
4. Old records and a save without changes stay as they are.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change on existing code)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: no library applies)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the pattern exists in this repository)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `updateEntitySummary`, `updateSummary` and `ChangeSummary`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** The summary gets `; content`. The summary escapes a comma, a semicolon and a backslash in a property name, and shortens the list of names so that the marker and the hook always fit in a stored field. `parseUpdate` reads the marker, the properties of the caller and those of a save hook, and all properties pass the same visibility check. A name that is not read whole is left out. The change list turns the marker into a field and serves the old summary form. Rejected: a new column on the audit record, which needs a change of the hash chain and of every backend.

**Files to modify:** internal/entitymanager/{audithook,savehook}.go, internal/visibility/{auditchanges,auditchanges_shape}.go, docs.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Stored audit summaries. One that lists changes in an unknown form names no property.

**Security-Sensitive Operations:** Withholding updates of hidden properties. The body is served with the entity, so its change tells a reader nothing hidden.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** TestAudit_UpdateSummaryNamesBodyChange and TestSaveHook_BodyChangeSummary (AC 1), TestEntityChanges_ContentChanged (AC 2, 3, 4), TestEntityChanges_CombinedContentChanged (AC 2), TestChangeSummary (AC 4).

**Edge Cases:** A property called `content`; a hidden property and the body in one update; a rename that rewrites a mention; a summary as long as a stored field may be; many names.

**Negative Tests:** A summary with an unknown shape or an entity id is not served.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** The new summary form must keep the existing visibility rules. TestEntityChanges_ContentChanged covers them with and without a hook.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/audit-log.md, docs/data-entry.md, docs/flows.md, docs/data-entry/api-reference.md.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** An independent design review asked to record body changes and to judge the properties of a save hook like those of the caller (finding 5). Both are in the approach.
