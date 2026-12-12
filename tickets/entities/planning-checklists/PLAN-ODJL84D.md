---
id: PLAN-ODJL84D
type: planning-checklist
title: 'Planning: Fixed notice on entity types and header on pages'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `notice:` on an entity type in schema.yaml (load check,
`/_schema`, MCP `schema` tool and write results, `rela schema` CLI, editable
through the Configure API like `description`); `header:` on a page in
data-entry.yaml (`/_config` pages and the sidebar payload); docs. Out: rendering
in the clients (rela-deck, rela-sail: separate repos and tickets); `when:`
conditions; a `deprecated:` flag; a Configure UI field for the key (client
repos).

**Acceptance Criteria:**
1. Schema load accepts a notice up to 500 characters and refuses a longer one, a line break, a control or bidi character (TestParse_EntityNotice).
2. A variant inherits its abstract type's notice and may override it (TestParse_VariantInheritsNotice).
3. `/_schema` carries `notice` on the type and omits the key when unset (TestToV1EntityType_Notice).
4. The MCP schema tool carries the notice in the overview and the detail (TestSchemaTool_Notice).
5. A page `header:` reaches the sidebar payload (TestPageScope_SidebarWire).
6. MCP create_entity and update_entity results carry NOTICE: for a type with a notice (TestWriteResult_Notice).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change; options were discussed with the maintainer before the ticket)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: a config string, no library applies)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: follows rela's own face notice)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `faces.<name>.messages.notice` (internal/metamodel/types.go FaceMessages): per-face plain text; the type notice follows its shape and its place in the detail banner.
- List/kanban/gantt `header:` (internal/dataentryconfig/config.go): markdown, sanitized by clients; the page header follows it.
- `texthazard.Find` with a length cap, as on a page tab `prompt:` (internal/dataentryconfig/page.go validatePagePrompt).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `EntityDef.Notice` (yaml `notice`), checked in
validateEntitySemantics by validateNotice. Served as `v1.EntityType.Notice`, MCP
entityTypeSummary/entityTypeDetail `notice`, CLI schema text and JSON.
`PageHeader.Header` (markdown), served unchanged through `/_config` pages and
SidebarPage. Rejected: `header:` on a detail view (one client only, misses forms
and MCP); `when:` (faces cover the per-entity case; needs predicate lowering and
redacted evaluation); `deprecated:` flag (behavior belongs in acl.yaml).

**Files to modify:** internal/metamodel/{types.go,loader.go}, .go-arch-lint.yml,
pkg/apiwire/v1/responses.go, internal/httpapi/api_v1.go,
internal/mcp/tools_schema.go, internal/cli/{schema.go,schema_json.go},
internal/dataentryconfig/page.go, docs-project guides, tests.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- Type notice: operator-authored schema.yaml, or a Configure API edit (`entities.*.notice` is editable). A Configure draft goes through `metamodel.Parse` in `configureHost.Validate` (pkg/relaserver/configure.go), so the same checks apply (TestConfigure_NoticeChecked). Checked at load: length cap 500 and `texthazard.Find` (refuses control, format/bidi, zero-width, line breaks), so it cannot hide or reorder text. Plain text: clients render it as text, never HTML.
- Page header: operator-authored data-entry.yaml markdown, the same trust as list `header:`; clients sanitize markdown on render.

**Security-Sensitive Operations:** None. Both values are configuration, which is
not a secret (AGENTS.md); they carry no entity data, so no ACL gate applies and
nothing varies per principal.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: the sidebar test runs the HTTP handler; the MCP test runs the tool handler)

**Test Scenarios:** see Acceptance Criteria.

**Edge Cases:** Empty notice (key omitted); exactly 500 multibyte characters
(accepted, counts runes); abstract with notice and variants with and without
their own.

**Negative Tests:** 501 characters, `\n`, U+202E, U+200B: load fails naming the
type and the character.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Clients ignore the key until rela-deck and rela-sail render it: follow-up tickets there.
- Public API goldens (archguard pkgapi) change: regenerate.
Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs-project GUIDE-schema (entity type keys) -> docs/schema.md
- [x] docs-project GUIDE-data-entry (pages) -> docs/data-entry.md

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-P7DJQ6O (significant, addressed: NOTICE section
on MCP write results), RR-JHUWFX4 (minor, addressed), RR-VR57935 (minor,
wont-fix), RR-BYFZYA4 (nit, addressed)
