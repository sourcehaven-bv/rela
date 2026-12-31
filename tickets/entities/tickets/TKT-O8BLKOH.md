---
id: TKT-O8BLKOH
type: ticket
title: Split the ygows Server into option groups and relay lanes
kind: refactor
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

`Server` in `third_party/ygows` had 63 methods and 38 exported fields, held by
plimsoll directives (TKT-N0IKN9).

The options move into embedded groups (`Hooks`, `MessageLimits`,
`WriteQueueOptions`, `IdleOptions`, `PersistenceOptions`, `AwarenessLimits`).
The attached relay and its outbound lanes move into `relayOutbound`. Methods
that only need the room maps move to `roomRegistry`. Names, locks and shutdown
order stay as they are. The README lists the split under "Changes from
upstream".
