---
id: RR-X6WLMX2
type: review-response
title: Tests miss redaction and face-scoped parity
finding: TestV1ListEntities_RowVersions covered one property as admin in the default world only.
severity: significant
resolution: 'Redaction case added by #214; TestV1ListEntities_FacedRowVersionsMatchGet added (row under a world matches the face GET, and a PATCH with the row token succeeds).'
status: addressed
---
