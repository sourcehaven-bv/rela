---
id: TKT-REC7P
type: ticket
title: 'Package split: storage/raw + storage/rooted for arch-lint enforceable boundary'
kind: refactor
priority: low
effort: m
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

Separate raw path operations from validated rooted keys. Restrict imports for
state and locking and keep existing filesystem behavior.
