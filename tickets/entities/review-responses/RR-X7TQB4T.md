---
id: RR-X7TQB4T
type: review-response
title: A missing database URL skips three postgres helpers
finding: The concurrency, webhook conflict and store bridge tests skipped without checking RELA_TEST_DATABASE_REQUIRED.
severity: minor
resolution: They now fail when the variable is set.
status: addressed
---
