---
id: RR-AQ09QTM
type: review-response
title: Pin pkg/reladocs browser-free in CI
finding: Nothing stopped pkg/reladocs from linking chromedp again.
severity: minor
resolution: ci.yml forbids chromedp in ./pkg/reladocs with and without -tags postgres.
status: addressed
---
