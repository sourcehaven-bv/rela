---
id: TKT-K3YYE
type: ticket
title: 'Arch lint: ban raw os.*/io I/O in high-level components'
kind: enhancement
priority: medium
effort: m
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

Prevent new direct filesystem operations in application code. Keep stream
handling available for requests and validated file handles.
