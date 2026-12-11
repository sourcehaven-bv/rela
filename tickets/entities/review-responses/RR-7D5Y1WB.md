---
id: RR-7D5Y1WB
type: review-response
title: Parse keys in Go, not SQL
finding: split_part on a key like hash-dot would read it as a legacy name.
severity: minor
resolution: Keys are allowlisted in Go by objectName before SQL sees them\; malformed forms count as foreign. TestCollectGarbageJudgesEachKey covers three such keys.
status: addressed
---
