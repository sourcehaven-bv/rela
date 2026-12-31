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

## 24 December 2026 follow-up for GitHub #34

Most of the 35 findings had been accepted before under other ids: the move of
the handlers to `internal/httpapi` changed them. Most of the others were entry
points or guards missing from the traces. An entry point called from its own
package was not drawn, so archplan reported it as never called. The diagram step now always draws
declared entry points, as it did for guards. The write mode guard was declared
on a function that runs once at startup; the declaration moved to the check
that runs per request.

New requests cover changesets, event subscriptions, a webhook, copies and the
relations of a policy and of a hidden risk. The other findings are accepted in
`.archplan/baseline.json`, each with a reason.
