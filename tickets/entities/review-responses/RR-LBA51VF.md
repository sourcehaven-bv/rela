---
id: RR-LBA51VF
type: review-response
title: Counter lock not verified and cursor range
finding: Exec of FOR UPDATE succeeds with zero rows; cursor years outside timestamptz
severity: nit
resolution: QueryRow Scan fails on a missing counter row; DecodeCursor bounds years 1..9999
status: addressed
---
