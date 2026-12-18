---
id: RR-RIUUM33
type: review-response
title: Audit floor opt-out lives in the same file as the period
finding: allow_short in retention.yaml lets whoever shortens the period also lift the floor; hot reload applies it at the next run.
severity: significant
resolution: Opt-out moved to server env RELA_RETENTION_ALLOW_SHORT_AUDIT. A shortened period applies only after 7 days (user decision); the pending change is logged and shown by the report.
status: addressed
---
