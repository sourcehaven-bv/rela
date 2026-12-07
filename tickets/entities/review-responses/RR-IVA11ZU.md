---
id: RR-IVA11ZU
type: review-response
title: No budget test for grouped summaries
finding: No storetest.Counting / AssertScaleFree test for the new read shapes.
severity: significant
resolution: Budget tests for summary=count on memstore and scale-free on sqlite; the Go-path shapes are covered by the scanType allowlist entry, not a scale-free claim.
status: addressed
---
