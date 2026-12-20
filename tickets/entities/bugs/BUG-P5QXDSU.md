---
id: BUG-P5QXDSU
type: bug
title: First CLI command after a write rebuilds the whole search index (looks hung)
description: The first rela command after any write rebuilds the whole on-disk search index, so create and link look hung for about 15s.
priority: high
effort: m
why1: Startup backfill reindexes every entity because indexIsCurrent sees store.LastModified after the watermark.
why2: The previous command's write updated the index through the observer but did not advance the backfill watermark.
why3: 'The watermark design only covered the backfill: a process holding the index lock was treated as a reader of the watermark, never a writer of it.'
why4: Commands are short-lived and each one is the next startup, so the cost lands on every write-then-command sequence; tests measured one startup at a time.
why5: No test exercised two consecutive processes over one on-disk index.
prevention: The lock holder advances the watermark on a clean close when its own writes are the newest change and no unlocked process wrote (stale marker). Unit tests pin each refusal case.
completed: "2026-12-20"
status: done
---

## Description

On the fs backend, the first `rela` command after any write rebuilds the whole
on-disk bleve search index before it does anything. In `tickets/` this takes
about 15 seconds with no output, so `create` and `link` look hung. A read that
follows a read is fast (0.6s).

## Reproduction

```bash
just build-cli
cp -R tickets /tmp/rr && cd /tmp/rr
B=<worktree>/bin/rela
time $B show TKT-QDR09VR          # 0.6s, index current
time $B update RR-X -P severity=minor   # 0.6s, write succeeds
time $B show TKT-QDR09VR          # 15s, full backfill
```

A goroutine dump (`timeout -s QUIT`) during the wait shows goroutine 1 in
`appbuild.backfillBleve` → `backfillBleveInto` → `bleveindex.IndexBatch`, called
from `openFSBackend`.

Alternating with an older `~/bin/rela` makes it worse: a different `indexFormat`
empties the index, so each binary rebuilds after the other (the old binary took
19s for `show` after the new one ran). A second concurrent process cannot take
the bbolt lock and also rebuilds, in memory.

## Cause

`indexIsCurrent` trusts the index only while `store.LastModified` is not after
the backfill watermark. Writes made through the observer update the index but
never advance the watermark, so every write invalidates it.
