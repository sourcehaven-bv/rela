---
id: RR-V8P30OV
type: review-response
title: Empty-ops early return left the form stale
finding: When the diff was empty the save returned without applying the stored value, so the form missed other users' rows.
severity: minor
resolution: settleUnchangedRows applies lastSeenServer and moves the base for idle fields; test added.
status: addressed
---
