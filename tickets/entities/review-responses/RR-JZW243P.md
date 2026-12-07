---
id: RR-JZW243P
type: review-response
title: Conversion after a migration served former-type versions
severity: significant
status: addressed
---

## Finding

CISO review on PR 281: migratedType accepted every rename row after the first
type change. For A -> (migration) B -> (conversion) C, readers of C got the A
version.

## Resolution

migratedType refuses a rename row whose type differs from the previous
version's, before or after the type change. An id rename that keeps the type
still passes. Tests and the ACL guide cover both cases.
