---
id: RR-KWUFZTS
type: review-response
title: DeleteMany chunks like minio-go does
finding: slices.Chunk duplicates minio-go's own 1000-key batching.
severity: nit
reason: The chunk keeps one error report per request and the 1000-key limit visible in this package; it costs nothing.
status: wont-fix
---
