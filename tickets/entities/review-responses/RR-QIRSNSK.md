---
id: RR-QIRSNSK
type: review-response
title: Conversion after a migration served former-type versions
finding: migratedType accepted every rename row after the first type change; after a migration then a conversion, readers of the new type got the oldest version (CISO review on PR 281).
severity: significant
resolution: migratedType refuses a rename row that changes the type, before or after the migration; pinned by TestHistory_FormerTypeNeedsAMigratedTypeChange.
status: addressed
---
