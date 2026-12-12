---
id: RR-JZAIASZ
type: review-response
title: Locked-row filter duplicated in validator
finding: validator.loadCandidates and validation.filterCandidates both skipped locked rows.
severity: minor
resolution: Removed the validator copy; filterCandidates is the single place.
status: addressed
---
