---
id: RR-B95EKF2
type: review-response
title: Writes normalize date properties the caller did not name
finding: Canonicalization runs over the whole property map, so an unrelated patch rewrites a legacy date.
severity: minor
resolution: 'Documented on canonicalizeStoredProps as intended: any write normalizes a legacy date of the entity, which is the migration''s end state.'
status: addressed
---
