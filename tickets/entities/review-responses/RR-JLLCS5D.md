---
id: RR-JLLCS5D
type: review-response
title: The SQLite backfill can give a later entity the time of an older one
finding: The oldest version of an id can belong to a deleted entity whose delete left no version.
severity: significant
resolution: Rows from before the upgrade get their last write.
status: addressed
---
