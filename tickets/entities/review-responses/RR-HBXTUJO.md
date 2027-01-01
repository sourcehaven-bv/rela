---
id: RR-HBXTUJO
type: review-response
title: Classify removed includes as schema files
finding: After an include is removed its path loses the schema allowlist and can hide a protective deletion from the filter
severity: significant
resolution: Use the baseline file classification for removals and verify deletion of a write-enforced validation.
status: addressed
---
