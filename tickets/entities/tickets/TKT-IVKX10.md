---
id: TKT-IVKX10
type: ticket
title: Archplan security declarations and a seqtrace routes suite
kind: chore
started: "2026-10-17"
completed: "2026-10-17"
status: done
---

## Description

Declare trust zones, guards, sinks and entry-point auth for archplan as marker
comments and GLOSSARY.md front matter, and add `SEQTRACE_SUITE=routes` to the
seqtrace demo: one request per route family, so traces show the identity and
access checks per route. The archplan security detectors read both.

## 19 December 2026 follow-up for GitHub #34

The routes suite now enables comments on the synthetic project. It checks that a
reader sees a 404 for a hidden target and a 403 for a visible task without
comment permissions. A manager can post a comment and list it after the reader's
refused delete. A fixed report exercises document permissions. The suite also
checks anonymous reads, search position, relations, jobs, manual list order and
conversions.

The PostgreSQL run produced 137 diagrams for 137 requests. A missing identity
can be rejected before the handler runs. Keep the weekly issue open until the
scanner confirms which handler traces still need coverage.
