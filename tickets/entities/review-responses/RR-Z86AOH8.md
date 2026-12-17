---
id: RR-Z86AOH8
type: review-response
title: Versioning rule misapplied
finding: Relation history on both endpoints is about read gating; relation versions have rel_record_id; tags are entity-only.
severity: minor
resolution: Design applies the rules per rel_record_id and drops the misapplied reference.
status: addressed
---
