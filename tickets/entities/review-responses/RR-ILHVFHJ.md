---
id: RR-ILHVFHJ
type: review-response
title: MinIO build pollutes shared Go caches
finding: go install wrote MinIO packages and modules into the job caches
severity: minor
resolution: Build with GOCACHE and GOMODCACHE under RUNNER_TEMP
status: addressed
---
