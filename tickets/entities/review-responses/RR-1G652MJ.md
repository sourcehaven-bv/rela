---
id: RR-1G652MJ
type: review-response
title: SQLite compound SELECT limit
finding: SQLite allows 500 terms per compound SELECT by default; a batch with more probes would fail.
severity: minor
resolution: sqlitestore answers the probes in chunks of 250; BatchOfManyProbes runs 300 probes on every backend.
status: addressed
---
