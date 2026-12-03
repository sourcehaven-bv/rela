---
id: RR-NZRMOXX
type: review-response
title: Already-published check must fail closed
finding: Treating any npm view error as exists would skip silently on a registry outage.
severity: minor
resolution: Skip only when npm view prints exactly the version; continue on E404; fail on any other error.
status: addressed
---
