---
id: IMPL-PWMMFM6
type: implementation-checklist
title: 'Implementation: command: documents render hidden fields and share a cache across principals'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Development

- [x] Inject the gated reader and reuse the redacted snapshot for the command, cache and concurrent render key.

## Quality

- [x] The admin-to-viewer test reproduced cached secret disclosure before the change. It now verifies separate initial renders and cache hits for both users. Document and export tests passed.
