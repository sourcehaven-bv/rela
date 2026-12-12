---
id: RR-WSTSOSF
type: review-response
title: Hook misses a concurrent append
finding: under READ COMMITTED a hook can miss an append committing concurrently
severity: minor
resolution: documented in pg.go; the missed op goes stale on apply via the base-version check and expiry removes it
reason: a missed op goes stale on apply through the base-version check and expiry removes it; documented in pg.go
status: wont-fix
---
