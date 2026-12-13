---
id: RR-V57N4TN
type: review-response
title: Deleting the target frees cap room
finding: A hook settled a submitted changeset as rejected once its last op went stale, so submit and delete bypassed the cap.
severity: significant
resolution: New status stale counts against the proposer and expires within 7 days; test StaleFreesNoCap.
status: addressed
---
