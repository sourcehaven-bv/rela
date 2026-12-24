---
id: TKT-AU75ACM
type: ticket
title: Split the channel stores into parts
kind: chore
priority: medium
effort: m
completed: "2026-12-24"
status: done
---

## Description

`filechannels.Store` and `sqlchannels.Store` were above the plimsoll method
limits and carried directives. Part of TKT-N0IKN9.

Both stores keep the operations on whole channels, their sessions and their type
records. The other parts of the `channels.Store` interface move to
`messageStore`, `readStore` and `tombstoneStore`. The parts of one store share
one `lockedDisk` (file backend) or one `conn` (SQL backend), so locks and
transactions are the same as before.

The directives are gone.
