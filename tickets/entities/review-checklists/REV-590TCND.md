---
id: REV-590TCND
type: review-checklist
title: 'Review: Report durable queue state and retry backlog'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Automated Checks
- [x] CLI tests, architecture checks, PostgreSQL lint and schema-pinned queue and tenant tests passed. Exercised both text and JSON in a scratch database.
## Manual Review
- [x] Verified both review fixes. Direct reporting accepts pool settings and inherits cancellation from the operator command.
