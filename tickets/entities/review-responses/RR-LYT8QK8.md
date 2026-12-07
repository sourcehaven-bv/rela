---
id: RR-LYT8QK8
type: review-response
title: Configure refuses old-layout configs and DB configs cannot migrate
finding: CheckDataEntry refuses a file with a pending migration, so every Configure save on a project with quick_entry or app.about would fail; rela migrate rewrites files only, so a database-stored config could never leave that state.
severity: critical
resolution: 'Decision 1: configedit migrates data-entry.yaml on read through a required injected func; the first save writes the new layout. Test planned.'
status: addressed
---
