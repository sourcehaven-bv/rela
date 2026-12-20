---
id: REV-FJTFTXV
type: review-checklist
title: 'Review: IdP webhook principal is outside the reserved prefix'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] Principal, ACL and visibility packages passed. The HTTP tests verify reserved principal rejection and the Lua action identity.

## Manual Review

- [x] The legacy spelling retains no grant after normalization. A second validation sees only the reserved assignment.
