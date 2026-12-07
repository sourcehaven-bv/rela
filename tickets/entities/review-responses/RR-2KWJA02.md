---
id: RR-2KWJA02
type: review-response
title: Health wait used /minio/health/live
finding: The live endpoint answers before the object layer is up and a crashed server cost 60s
severity: minor
resolution: Poll /minio/health/cluster and stop waiting when the process exits
status: addressed
---
