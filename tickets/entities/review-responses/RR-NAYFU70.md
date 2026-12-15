---
id: RR-NAYFU70
type: review-response
title: Each erasure read every soft-deleted entity
finding: The recheck used ListMarked per row.
severity: minor
resolution: MarkedFaces reads ids and faces only, in chunks of 16. TestSweeper_RecheckReadsPerChunk.
status: addressed
---
