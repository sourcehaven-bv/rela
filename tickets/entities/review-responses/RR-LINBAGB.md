---
id: RR-LINBAGB
type: review-response
title: Validator locked test did not exercise the new filter
finding: The validator dropped locked rows at listing, so its test passed before the change.
severity: minor
resolution: 'With the duplicate removed the validator test goes through filterCandidates and asserts the not_checked rows; a validation test covers per: face and per: entity with a locked prime.'
status: addressed
---
