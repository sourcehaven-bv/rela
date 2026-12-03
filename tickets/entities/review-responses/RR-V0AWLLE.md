---
id: RR-V0AWLLE
type: review-response
title: No live test for stray per_group
finding: per_group without group_by is decided by the list handler.
severity: nit
reason: The list handler answers 400 and the hub replays that status like any other; no live-specific rule.
status: wont-fix
---
