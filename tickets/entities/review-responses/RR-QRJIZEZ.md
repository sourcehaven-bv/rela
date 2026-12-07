---
id: RR-QRJIZEZ
type: review-response
title: Leftover app.about silently ignored
finding: The unknown-key check covers top-level keys only, so a leftover app.about after a conflict would be dropped silently.
severity: significant
resolution: 'Decision 2: both old paths are refused by name with a moved-to hint; conflict tests for both.'
status: addressed
---
