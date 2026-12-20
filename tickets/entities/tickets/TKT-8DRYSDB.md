---
id: TKT-8DRYSDB
type: ticket
title: 'Derived index reconcile: keep indexes a newer layout or a failed replacement still needs'
kind: chore
priority: low
effort: m
status: backlog
---

## Description

Follow-up of TKT-J7R3HK6, which made every pgstore derived-index family create
before it drops. Two gaps remain.

1. During a rolling deploy an old process that reconciles at open drops the indexes a newer build created, because it sees them as orphans. A layout-versioned name prefix, or a rule never to drop an owned index of a newer layout, would stop this.
2. When a replacement create fails (for example duplicates under a new unique shape), the old index is still dropped, so the table can end up with no uniqueness enforcement. Keep the orphan until its replacement exists.

`CREATE INDEX CONCURRENTLY` is a related option to shorten write blocking, but
it needs a non-transactional reconcile flow.
