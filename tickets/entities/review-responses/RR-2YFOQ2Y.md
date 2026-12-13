---
id: RR-2YFOQ2Y
type: review-response
title: The highest reserved id query could not use its index
finding: Every live create of a sequential type runs the query. Its filter did not match the index, so Postgres read every reserved id.
severity: significant
resolution: 'The query uses the same range as the highest stored id. Test: TestHighestReserved_UsesIndex runs EXPLAIN.'
status: addressed
---
