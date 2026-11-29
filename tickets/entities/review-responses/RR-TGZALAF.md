---
id: RR-TGZALAF
type: review-response
title: Date and decimal cells differ by backend
finding: yaml time.Time vs pg strings; decimals as floats.
severity: minor
resolution: 'Plan: write canonicalizes date cells to strings and decimals to strings; sum uses exact decimal; round trip in storetest.'
status: addressed
---
