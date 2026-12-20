---
id: REV-J94ROHX
type: review-checklist
title: 'Review: command: documents render hidden fields and share a cache across principals'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] The admin-to-viewer test reproduced cached secret disclosure before the change. It now verifies separate initial renders and cache hits for both users. Document and export tests passed.

## Manual Review

- [x] The cache already separated config IDs. It now binds caller and visible input too. Command markdown exports read through the same gate.
