---
id: PLAN-9OSBY8V
type: planning-checklist
title: 'Planning: Edit this page links on the docs site'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: an "Edit this page" link on each docs page of the mkdocs site,
pointing at the file to edit on GitHub. Out: the landing and 404 pages; edit
links in the data-entry app.

**Acceptance Criteria:**
1. A page generated from docs-project links to its entity file (docs/schema.md links to docs-project/entities/guides/GUIDE-schema.md).
2. A page built by rela-docs links to its manual source (tutorials/record-collection-tutorial.md links to tutorials/record-collection/manual.md).
3. A hand-written page links to itself under docs/ (transforms.md).
4. A generated page whose header names no source shows no link.
5. `mkdocs build --strict` passes.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change)
- [x] Searched for existing libraries that solve this problem (mkdocs `edit_uri` only maps docs_dir to the repo, which points at generated files)
- [x] Checked codebase for similar patterns or reusable code (scripts/generate-docs.lua already writes a header comment)
- [x] ~~Looked for reference implementations in other projects~~ (N/A: an mkdocs hook setting page.edit_url is the standard approach)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** mkdocs `edit_uri` rejected because it would link to
generated files.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** generate-docs.lua names the source entity file in the
header comment it already writes. site/hooks.py reads that header in
on_page_markdown and sets page.edit_url; rela-docs outputs are mapped by a small
dict matching the justfile; other pages link to docs/<path>. main.html renders
the link when page.edit_url is set. Alternative rejected: front matter, which
would render differently on GitHub and add noise.

**Files to modify:** scripts/generate-docs.lua, docs/*.md (regenerated),
site/hooks.py, site/mkdocs.yml, site/theme/main.html, site CSS.

## Security Considerations

- [x] Input sources identified (only repo files at build time)
- [x] Input validation approach defined (header regex; path must end in .md, otherwise no link)
- [x] ~~Security-sensitive operations identified~~ (N/A: static site, no runtime input)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no error paths at runtime)

**Input Sources & Validation:** docs/*.md headers, written by our own generator.

**Security-Sensitive Operations:** None.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Build the site and check the link on one page of each kind;
check that every edit link resolves to an existing file.

**Edge Cases:** Old-style header without a path gives no link.

**Negative Tests:** Header with no .md path returns None.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (s)

**Risks:** A new rela-docs output not added to the dict links to the generated
file; the dict sits next to a comment that names the justfile.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: site feature, no docs change)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: no docs change)

**Documentation Impact:** N/A

## Design Review

- [x] Design reviewed inline before implementation (small change; no findings)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no findings)

**Design Review Findings:** None
