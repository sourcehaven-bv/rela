---
id: RR-SFIIMNV
type: review-response
title: 'macOS: {project} as a search path exposes the project'
finding: '[security] With reads unconfined, a {project}-based search path lets an entity body reach .rela by a relative path.'
severity: minor
resolution: 'docs/transforms.md: use {project} only as a direct file argument on macOS or when unconfined.'
status: addressed
---
