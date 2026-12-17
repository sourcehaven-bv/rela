---
id: RR-0NQGI8H
type: review-response
title: Fixes and version paths without a test that can fail
finding: No test failed without the attribution in deleteRelation, the proposal on relation versions, or the sqlite column on the marked and version tables.
severity: significant
resolution: New sqlite end-to-end test for unrelate with a trigger, relation delete and rename; new migration test for all six tables.
status: addressed
---
