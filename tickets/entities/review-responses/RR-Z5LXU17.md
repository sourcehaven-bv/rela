---
id: RR-Z5LXU17
type: review-response
title: CLI --min-age ignores RELA_S3_GC_MIN_AGE
finding: The flag defaulted to a hard-coded 1h.
severity: minor
resolution: --min-age is optional; without it the command uses RELA_S3_GC_MIN_AGE from the same configuration, default 1h. The output names the age used.
status: addressed
---
