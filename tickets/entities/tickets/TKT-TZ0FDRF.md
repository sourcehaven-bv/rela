---
id: TKT-TZ0FDRF
type: ticket
title: Register scheduled workflows after repo recreation
status: done
kind: chore
---

After the repository was recreated, GitHub Actions registered only the workflows that ran on the first pushes. The scheduled and manually started workflows (security scans, release, tag release, fuzz sweep, scale run and the weekly archplan check) were never registered, so they did not run.

A push to the default branch that changes a workflow file registers it. Each of these files gets one comment line that shows how to start it by hand.
