---
id: TKT-IA8DA1T
type: ticket
title: 'Live views: delta frames for list subscriptions'
kind: enhancement
priority: high
effort: m
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

A board client keeps a list fresh by refetching it after every `live:changed`
frame, or by polling every cell. The server-driven UI spike (RES-YX09WX4,
`.ignored/sdui-spike/FINDINGS.md` item 6) showed the bff re-reads every cell on
each poll.

Add a delta mode to live list subscriptions. A subscription to a list path
(`/api/v1/{plural}?...`) can ask for `"mode": "delta"`. The stream then sends
`live:delta` frames instead of `live:changed`:

- The first frame is a reset with every row of the replayed page.
- Later frames carry the rows that were added or changed, the ids of rows that left, the row order when it moved, and the list meta when it moved.

The hub keeps, per delta subscription, the rows it last sent and the rows of the
latest replay, keyed by row id with a hash of each row's JSON. The delta is
computed when the stream drains, so several rounds coalesce into one frame.

## Security

The replay is the existing gated GET as the subscriber, so a row's content and
hash cover only what that principal reads. A removal names only an id the stream
sent to that client before. A hidden entity that changes, or a new one, never
appears. A hidden property change does not move the row hash. A frame shows
nothing that polling the same GET would not.

## Out of scope

Skipping replays whose query reads none of the changed types: TKT for
type-scoped rounds.
