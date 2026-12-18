---
id: RR-N75NW6Y
type: review-response
title: Worlds manual no longer built in rela CI
finding: Manuals with screenshot or page islands have no build path in rela.
severity: significant
reason: rela-deck CI builds the worlds manual from the pinned rela module with rela-deck-docs-postgres. That is the only binary that can render screenshot and page islands. Moving the manual sources there is a follow-up.
status: wont-fix
---
