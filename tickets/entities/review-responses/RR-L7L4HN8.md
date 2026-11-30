---
id: RR-L7L4HN8
type: review-response
title: End-to-end test does not drive the DELETE
finding: The remove half of the claim was only checked at the affordance layer.
severity: minor
resolution: The data-entry test now sends the DELETE and expects 403 with the not-removable rule id.
status: addressed
---
