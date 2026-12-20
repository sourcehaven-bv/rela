---
id: RR-002GG2A
type: review-response
title: Clock jump relies on changeset expiry being longer than LongLook
finding: Prune after the 24h jump would remove the fixture changesets if LongLook neared their 7-day expiry.
severity: minor
reason: Such a change fails the test loudly at once; the margin is 6 days.
status: wont-fix
---
