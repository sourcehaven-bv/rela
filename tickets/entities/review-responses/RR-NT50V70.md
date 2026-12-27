---
id: RR-NT50V70
type: review-response
title: A split rename can lose the counter after a crash
finding: A split returns early when no row is left to move. After a crash between the rows and the counters, a second run never copies the counters, and a deleted number can return under the new type.
severity: significant
resolution: The split copies the counters also when nothing is selected. Pinned by TestRenameMovesSequenceCounters.
status: addressed
---
