---
id: RR-UOR5HKV
type: review-response
title: Lost batch method would go unnoticed
finding: The per-type fallback gives identical verdicts, so a production gate losing BatchRowGate only costs store calls.
severity: significant
resolution: Compile checks for DeclarativeGate, ctxRowGate and aclReadGate; store-call budget tests in visibility and httpapi that fail when the batch branch is disabled; countingGate forwards and counts batch calls.
status: addressed
---
