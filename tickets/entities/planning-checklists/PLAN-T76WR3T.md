---
id: PLAN-T76WR3T
type: planning-checklist
title: 'Planning: List group colours accept shades and palette colours'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: group `color` accepts a hue, a kit shade and a `palette.colors` name; the served group carries its style class; the SPA paints the dot from it. Out: calendar, gantt and sankey source colours (still bare names); a Configure editor for group colours (none exists).

**Acceptance Criteria:**
1. `red/700` validates and paints `--rl-kit-red-700` (Go and SPA unit tests).
2. `brand` under `palette.colors` validates and paints `--rl-custom-brand`.
3. `red` still paints the bare-hue dot; with no `class` the SPA falls back to `color`.
4. `pink`, `red/750`, `purple/500` and an undefined palette name fail config load with the list id and group index.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change reusing ParseColor)
- [x] ~~Searched for existing libraries~~ (N/A: reuses ParseColor, no new parsing)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the pattern exists in this codebase)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A: small change.

**Existing Solutions:**
Reuses `ParseColor` and `Color.StyleClass` (internal/dataentryconfig/colors.go) and the serve-time class pattern of `ResolveKanbanCellClasses` (validate_kanban_cells.go).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
rela: `validateListGroupColors` checks each group with `ParseColor(color, cfg.OperatorColors())`; `ListGroup.Class` (`yaml:"-"`, `json:"class,omitempty"`) is filled at serve time by `ResolveListGroupClasses` from `resolveListDirections`, which copies the groups slice. rela-deck: `groupColor()` uses `styleSwatch(class)?.status ?? namedColor(color)`.

**Files to modify:**
rela: internal/dataentryconfig/{groupby,validate_groupby,colors}.go, internal/httpapi/schema_handler.go, pkgapi goldens, docs/data-entry.md. rela-deck: frontend/src/composables/useListGrouping.ts, frontend/src/types/config.ts, tests.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
app.yaml `group_by.groups[].color`, operator-written. Allowlist via ParseColor (fixed hue map, fixed shade list, names present in `palette.colors` whose grammar is `^[a-z][a-z0-9-]*$`). Invalid: config load fails. `class` is never read from YAML (`yaml:"-"`). The SPA re-checks `class` with FILLED_CLASS before building a CSS custom property name. Threat model in the shared notes and in the PR.

**Security-Sensitive Operations:**
None beyond building a CSS `var()` name, which is allowlisted on both sides.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
TestValidateListGroupColors (each form, each failure), TestResolveListGroupClasses, TestResolveConfigDirections_ListsAndKanbans (served class); SPA: useListGrouping.test.ts group colours, FlyoutList.test.ts rendered dot.

**Edge Cases:**
Empty colour: no class, no dot. Alias shade `gray/50`: canonical `kit-grey-50`. Palette absent: operator name rejected. Served copy must not mutate the shared config (slice copy, tested).

**Negative Tests:**
Unknown hue, unknown shade, purple shade, undefined palette name: config error naming list and group index. Forged class: SPA shows no dot.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Shared slice mutation of live config (fixed by copying, tested). Older SPA shows no dot for a shade (accepted; `color` kept on the wire).

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
docs/data-entry.md: § Color names and the `group_by` groups table.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-C8XJOB3, RR-8807CO6, RR-17DOZQ2 (significant, addressed), RR-H9IJANB, RR-X3N4CCP (minor, addressed).
