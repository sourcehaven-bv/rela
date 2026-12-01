---
id: IMPL-XI2HWV4
type: implementation-checklist
title: 'Implementation: Sanitise webhook markdown on the server'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: string-in, string-out tests; the HTTP test uses the existing newHookTestApp helper)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: the expected sanitised text is the thing under test)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no object in scope)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: not run against a live server; TestWebhookRoutes_SanitizesBody posts to a real hook route and reads the stored entity)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Prototype round trips of images, javascript/data links, raw HTML, autolinks, headings, lists, tables and angle brackets were checked by hand before coding. go test passes for internal/ingest, htmlmd, subscription, lua and httpapi. A security reviewer agent tried entity, escape and code-span bypasses and found none.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned): a sanitiser error falls back to escaping, by design; nothing is lost
- [x] No debug code left behind
