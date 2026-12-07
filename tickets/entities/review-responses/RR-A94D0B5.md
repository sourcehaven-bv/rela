---
id: RR-A94D0B5
type: review-response
title: Purge can remove the delete fence
finding: A purge can remove the delete row that fences off a reused id, so an earlier entity's former-type versions became readable.
severity: significant
resolution: migratedType refuses when any create, delete or purge follows the version; pinned by TestHistory_FormerTypeNeedsAMigratedTypeChange.
status: addressed
---
