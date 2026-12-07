---
id: RR-TQ21OQ5
type: review-response
title: memstore budget test cannot tell the paths apart
finding: It only compared call counts at 10 and 50.
severity: minor
resolution: Asserts the one GraphQuery of the store path's fallback; the sqlite twin asserts one GraphGroupHeaders and scale-free rows.
status: addressed
---
