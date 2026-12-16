---
id: TKT-5MCJHGV
type: ticket
title: Exact change-listener catch-up on postgres (xid8 + snapshot xmin)
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

The pgstore change listener catches up by `rela_seq` with a fixed overlap
(`catchUpOverlap = 100`). It assumes no transaction holds a seq while more than
100 later writes commit. With concurrent write transactions that assumption
breaks and a change can be skipped. Replace the heuristic with the exact
catch-up the package already describes: record `xid8` per change and advance the
watermark only to `pg_snapshot_xmin`.

## Done when

- A test with a long transaction holding a low seq while more than 100
later writes commit sees every change.
- Re-emission stays idempotent for consumers.
