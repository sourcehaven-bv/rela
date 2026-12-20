---
id: RR-3OY94V7
type: review-response
title: Concurrent phase no longer erases on fs
finding: With LongLook and a minute per read, no erasure raced the deletes and appends on fs and mem.
severity: significant
resolution: 'Split into subtests: deletes and appends with SecondLook, renames with the production wait.'
status: addressed
---
