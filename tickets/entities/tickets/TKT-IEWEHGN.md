---
id: TKT-IEWEHGN
type: ticket
title: Daily Dependabot; auto-merge patch/minor only after human approval
kind: enhancement
status: wont-fix
---

Dependabot runs daily with cooldown. The auto-merge workflow enables auto-merge
for patch and minor updates only and no longer approves with the App, so each PR
waits for CI and one human approval.

## Disposition

The daily schedule landed in #2694. The later auto-approval policy in #155 and
#253 superseded the human-only approval requirement.
