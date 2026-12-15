---
id: TKT-5P13UGG
type: ticket
title: Correct the ViewConfig condition godoc on a failed compile
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The godoc of `ViewConfig.Condition` calls a condition that does not compile a
startup error. In fact `rela validate` refuses it, while the server logs it and
still starts, and that view answers HTTP 500 (GitHub issue 455).

## Acceptance criteria

1. The godoc states what `rela validate`, the server and the view do.
2. No other file gives the wrong statement; `GUIDE-data-entry` already states it correctly.
