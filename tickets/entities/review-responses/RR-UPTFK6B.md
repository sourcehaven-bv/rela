---
id: RR-UPTFK6B
type: review-response
title: Pile and comment routes and entity changes
finding: Entity edits reach pile views only through other rounds.
severity: minor
resolution: A graph write starts a full round, which replays every subscription; documented in live_wakes.go.
status: addressed
---
