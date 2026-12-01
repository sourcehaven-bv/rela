---
id: RR-2OSYFGM
type: review-response
title: Hooked UpdateEntity skips the structural pre-check
finding: Invalid input reaches the hook; updateCore still validates the result.
severity: minor
reason: 'Intended: the hook may fix the value (RES-CMIRNKV: runs before structural validation). PatchEntity never had the pre-check.'
status: wont-fix
---
