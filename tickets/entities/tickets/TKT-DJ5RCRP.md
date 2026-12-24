---
id: TKT-DJ5RCRP
type: ticket
title: Split sqlitestore.Store into session and parts
kind: refactor
priority: low
effort: m
completed: "2026-12-24"
status: done
---

## Description
`sqlitestore.Store` declared 64 methods and carried plimsoll directives to allow
it. Move them onto parts that each run on one shared `session`: entity reads and
writes, relation reads and writes, graph queries, and attachments. Subscribers
and observers move to a `hub`. Behaviour does not change. Part of TKT-N0IKN9.
