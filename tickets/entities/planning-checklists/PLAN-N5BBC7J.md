---
id: PLAN-N5BBC7J
type: planning-checklist
title: 'Planning: Sanitise webhook markdown on the server'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: every markdown body a declarative webhook fills (create_if_missing.content, append_section). Out: properties (not markdown), feed subscriptions (they escape values per kind; their link-position values are a possible follow-up), Lua webhooks.

**Acceptance Criteria:**
1. An image, raw HTML and a javascript:/data: link in a webhook value are removed from the stored body; link text stays (TestWebhookRoutes_SanitizesBody).
2. A value in template link position with a bad scheme loses its target (TestInterpolateBody_Sanitize).
3. Headings, lists, code, http/https/mailto links survive (TestSanitizeMarkdown).
4. Oversize input is escaped, not stored raw (TestSanitizeMarkdown_FailsClosed).
5. Text < and > survive the htmlmd round trip (TestFromHTML_AngleBracketsStayReadable).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change reusing htmlmd)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: htmlmd already wraps bluemonday, the reference sanitiser)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** internal/htmlmd (goldmark + bluemonday + html-to-markdown, allowlist with http/https/mailto) used by sync connectors and feeds. A custom goldmark AST editor was rejected: link and image nodes carry no source span.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** ingest.SanitizeMarkdown = htmlmd.FromHTML(htmlmd.ToHTML(md)), fail closed with EscapeMarkdown. Source gains SanitizeBody(); webhooks return true, feeds false. interpolateBody sanitises the whole expanded body when set. Alternatives: per-value sanitising (misses template link position); escaping ValueRaw (breaks producers that send markdown on purpose).

**Files to modify:** internal/ingest/{ingest.go,sanitize.go}, internal/htmlmd/htmlmd.go, internal/httpapi/webhook_routes.go, internal/subscription/source.go, tests, docs/webhooks.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Webhook body, query and allowed headers from any caller authorised for /hooks/*. Allowlist of elements and schemes in htmlmd. On sanitiser error the body is escaped.

**Security-Sensitive Operations:** Storing markdown that other users render. No errors are returned to the caller.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria; the HTTP-level test posts to a hook and reads the stored entity.

**Edge Cases:** empty body; reference-style link with data: target; autolink with javascript:; input over 1 MiB; NUL bytes (removed before sanitising).

**Negative Tests:** oversize input; bad schemes; images; raw HTML.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Body text is normalised (soft wraps joined, list markers). Rendering is unchanged; documented. Operator template images in webhooks are removed; documented. Cost: up to a few goldmark passes per delivery, bounded by MaxInput. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/webhooks.md (new Sanitising section).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-EF1W3JM, RR-MTPMYNB, RR-60OEXB7, RR-LIATZGM (significant, addressed); RR-GVZ9W80, RR-W8PDSLP (minor).
