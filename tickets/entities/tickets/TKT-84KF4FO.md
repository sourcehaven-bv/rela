---
id: TKT-84KF4FO
type: ticket
title: Auto-approve Dependabot PRs
kind: chore
priority: medium
effort: xs
started: "2026-12-02"
completed: "2026-12-02"
status: done
---

## Description

Dependabot PRs waited for a human approval that added no control: a reviewer
sees only a version or hash. PROCEDURE-ojo4 1.1 and PROCEDURE-totr step 4
(Atlas) now let a machine account approve them. `dependabot-auto-merge.yml` runs
a dependency vulnerability scan, then approves with the GitHub App and enables
auto-merge, only when Dependabot made the last push. PR #155.
