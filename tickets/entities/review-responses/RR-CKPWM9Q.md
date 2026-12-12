---
id: RR-CKPWM9Q
type: review-response
title: JSONB doc altered proposed values
finding: pg stored doc as JSONB which reorders keys and changes sizes; diverged from KV
severity: significant
resolution: doc and summary are BYTEA; values are compacted on append and edit so both backends store the same bytes; round-trip test checks compaction and key order
status: addressed
---
