---
id: RR-UHNYLX7
type: review-response
title: Migrate --to s3 checked the object before taking the lock
finding: 'Design: migrate uploaded and checked the object before the shared lock, so GC could delete it between check and row flip, leaving a row naming a missing object.'
severity: significant
resolution: The existence check and re-upload run inside the transaction after the shared object lock (rowToObject), as on the write path.
status: addressed
---
