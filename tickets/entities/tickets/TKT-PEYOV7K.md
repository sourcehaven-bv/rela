---
id: TKT-PEYOV7K
type: ticket
title: 'uihost: Watch accepts the callers _events accepts'
kind: enhancement
priority: high
effort: s
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

## Description

`uihost.Host.Watch` refuses a caller without a named user
(`errWatchNoPrincipal`). In rela's default open mode (no sign-in, loopback)
every caller is anonymous, so every UI stream that uses `Watch` ends at once as
static. The SPA's `/api/v1/_events` stream accepts the same caller and is live.
Found while running the Halyard UI (FEAT-DRUYKUW) on a default project: a write
by one browser never reached another.

Change: `Watch` accepts exactly the callers `/api/v1/_events` accepts. A mode
that refuses anonymous callers refuses them at the `/api/` edge, before `Watch`
runs. Anonymous callers share one identity, as on `_events` (`liveHub.replace`):
16 subscriptions per watch apply, the 64-per-identity total does not, and the
gantt cap bounds them all together.

## Acceptance criteria

1. In open mode an anonymous `Watch` gets its first round and a round with
the changed key after a write.
2. In JWT mode and in any mode with a declarative ACL, the anonymous
request is refused with 401 before `Watch` runs, the same as `_events`. Header
mode without an ACL accepts anonymous callers on both.
3. A context without the edge mark is still refused.
4. DEC-QN21QLD records the rule.
5. The loopback reads of watch rounds in flight across every watch are
bounded, because they are not shared between connections as `_events` replays
are.
