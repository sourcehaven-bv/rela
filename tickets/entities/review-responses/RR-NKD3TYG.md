---
id: RR-NKD3TYG
type: review-response
title: Tenant erase left S3 objects and versioned buckets kept bytes
finding: 'Design: dropping the schema made the tenant''s objects unreachable for GC; versioned buckets keep deleted bytes.'
severity: significant
resolution: Erase deletes the tenant prefix under the tenant lock before DROP SCHEMA and repeats on rerun; versioned or suspended buckets are refused at client construction.
status: addressed
---
