---
id: RR-P02MXZ3
type: review-response
title: Local coverage-check fails without MinIO
finding: The s3blob floor made just coverage-check fail at 9.3% on machines without an S3 server
severity: significant
resolution: The s3blob exclusion stays in .testcoverage.yml marked local-only; the Test job drops local-only lines and checks the 71% floor
status: addressed
---
