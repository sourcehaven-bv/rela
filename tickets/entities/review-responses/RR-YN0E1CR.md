---
id: RR-YN0E1CR
type: review-response
title: show_changeset follows an entity the caller may no longer read
finding: A rename or delete of such an entity would show through.
severity: minor
resolution: Targets are checked with the caller's reader; a hidden and a deleted one look the same.
status: addressed
---
