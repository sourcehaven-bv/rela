---
id: RR-PVS8LDC
type: review-response
title: Lock, column type and cleaning of the new column
finding: The migration takes an exclusive lock on four tables, and JSONB refuses a NUL character.
severity: minor
resolution: Nullable TEXT with IF NOT EXISTS only; WithProposal cleans and caps the strings.
status: addressed
---
