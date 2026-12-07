---
id: RR-P7ORIX3
type: review-response
title: Delete then restore fences the lineage
finding: A delete undone by a restore also fences former-type versions.
severity: minor
reason: Fails closed with an explicit version_unreadable error; telling a restore from an id reuse needs store support. Rare after a type rename.
status: deferred
---
