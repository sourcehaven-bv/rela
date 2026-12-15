---
id: RR-ILR5HWJ
type: review-response
title: YAML merge keys bypass the unknown key check of a role
finding: A merged key is skipped by the check, and a merged conditional entry fails to parse.
severity: minor
resolution: Merge keys are resolved before the check. TestRowGrants_LoadResolvesMergeKeys.
status: addressed
---
