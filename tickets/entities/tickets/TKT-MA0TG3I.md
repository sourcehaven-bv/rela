---
id: TKT-MA0TG3I
type: ticket
title: Run Dependabot auto-merge on pull_request
kind: chore
priority: high
effort: xs
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

GitHub now blocks `pull_request_target` on public repositories by default, so
the Dependabot auto-merge workflow fails at startup and every bump needs a
manual approval. Switch the trigger to `pull_request` and read the App
credentials from Dependabot secrets.
