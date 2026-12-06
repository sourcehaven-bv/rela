---
id: TKT-TQ0JXZR
type: ticket
title: Analyze cache per reader; documents as Markdown
kind: enhancement
priority: high
effort: m
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

## Description

Two reads a server-built UI needs are missing or too slow (found while porting
data-entry to Halyard, FEAT-DRUYKUW):

- `GET /api/v1/_analyze` reads every entity on every call and takes seconds
on a large project; a dashboard's validation tile calls it on each load and each
live round.
- `GET /api/v1/_documents/...` answers HTML only. A non-browser client (the
terminal and native Halyard clients) needs the Markdown the document was
composed from.

Change:

- A per-reader cache of the analysis, keyed on the reader (principal,
membership closure, unmatched-verified flag), world, UTC day, schema snapshot,
ACL policy value and the change feed head; one-minute TTL; concurrent misses
share one run; a run whose request ended is not kept; 64 entries, oldest
dropped; `as_of` reads are never cached.
- `format=markdown` on both document reads answers `{"markdown": ...}`. The
cached Markdown of a command-rendered document is paired with its HTML by hash.

## Acceptance criteria

1. A repeat analysis read by the same reader in the same state is served from
the cache; another reader, a write the server has seen, a reload or the TTL
makes a new run.
2. No cache without a bound request under a Declarative policy, without a
counting feed, for an `as_of` read, or for an uncomparable policy value.
3. Concurrent misses run once; a cancelled run is not kept; a full cache
drops its oldest entry.
4. `format=markdown` answers Markdown on both document kinds; another format
is 400 before anything renders.
5. A cached Markdown file is served only with the HTML it was rendered with.
