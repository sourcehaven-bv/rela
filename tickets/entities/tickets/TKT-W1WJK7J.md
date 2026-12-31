---
id: TKT-W1WJK7J
type: ticket
title: Split pgstore.Store into session and parts
kind: refactor
priority: low
effort: m
completed: "2026-12-24"
status: done
---

## Description
`pgstore.Store` declared 64 methods and carried plimsoll directives to allow it.
Move them onto parts that each run on one shared `session`: entity reads and
writes, relation reads and writes, graph queries, attachments, derived schema
and advisory locks. Subscribers and observers move to a `hub`. Behaviour does
not change. Part of TKT-N0IKN9.
