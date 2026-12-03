---
id: PLAN-N7IUMIJ
type: planning-checklist
title: 'Planning: Markdown fields in declarative webhooks'
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a `markdown:` list on webhooks; listed body refs resolve as
markdown in `create_if_missing.content`; load-time refusal everywhere else. Out:
markdown in `append_section`, properties, find or set; query/header refs as
markdown.

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. A listed field keeps its line breaks in new content and loses NUL bytes (route test).
2. Unlisted fields and all properties stay flattened (route test).
3. A listed ref in a property, find.values, default find.match, set or append_section fails the load (config tests).
4. Markdown in new content plus an append_section step fails the load (config test).
5. A non-`body.` entry fails the load (config test).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small option on existing machinery)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: config-only change on in-tree code)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the in-tree feed rule is the reference)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A: small option on existing machinery.

**Existing Solutions:** No library needed. Prior art:
`subscription.validateRefs` (internal/subscription/config.go) for the load-time
rule, and `ingest.interpolateBody` (internal/ingest/ingest.go) with
`ValueMarkdown`, which already keeps lines and strips NUL in create content.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `Webhook.Markdown []string`. `webhookPayload.Kind`
returns `ingest.ValueMarkdown` for listed refs, else `ValueRaw`.
`ingest.interpolateBody` already keeps lines for ValueMarkdown only in create
content and strips NUL. `validateWebhookMarkdown` mirrors
`subscription.validateRefs`. Template ref parsing moves to
`ingestspec.TemplateRefs`, shared by both. Alternative rejected: a Lua
request-scoped action, because it runs as the caller and the mail fetcher has no
persoon.

**Files to modify:** internal/dataentryconfig/{webhook,validate_webhooks}.go,
internal/httpapi/webhook_routes.go, internal/ingestspec/validate.go,
internal/subscription/config.go, docs/webhooks.md

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Threat model. Inputs: (1) `markdown:` config,
operator-authored, validated at load by allowlist (must be `body.<path>`, may
appear only in create content); invalid config fails the load. (2) The webhook
body, from a producer authenticated by the fronting proxy, bounded by
max_body_bytes. Output path: the new entity content only. Threats: a producer
forging sections in an existing entity (mitigated: markdown never reaches
append_section, and create content with markdown cannot be combined with
append_section); markup/script injection (renderer emits no raw HTML; NUL
stripped); markdown leaking into properties or match keys (flattened, and listed
refs refused there at load).

**Security-Sensitive Operations:** Entity create via entitymanager as the
webhook principal; unchanged ACL and audit.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** 1-2: TestWebhookRoutes_MarkdownKeepsLinesInNewContent. 3-5:
TestValidateWebhooks markdown cases.

**Edge Cases:**
<!-- List specific edge cases and expected behavior. Consider:
- Empty/null/missing values
- Boundary values (0, -1, MAX_INT)
- Special characters, unicode, null bytes
- Concurrent access
- Resource exhaustion
-->

**Negative Tests:** Every misplaced markdown ref: config load error naming the
path.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Section forgery via markdown headings: refused at load. Large bodies:
existing body cap.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/webhooks.md: new "Markdown fields" section.

## Design Review

- [x] Run `/design-review` before starting implementation (run after a first implementation; findings applied)
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-Y4JRXMT, RR-5R8GQQG, RR-JYHTZK3, RR-VGKTMUM,
RR-AHMPWOW, RR-MOQPI7Y (no critical or significant). Security review: no
findings.
