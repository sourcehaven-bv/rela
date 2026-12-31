---
id: RR-RZOM6PZ
type: review-response
title: Test gaps against the acceptance criteria
finding: No test fails a create after the counter advanced, none shows that planning a changeset leaves the counter alone, none restores through HTTP, and the budget test for an imported block is missing.
severity: minor
resolution: Added TestSequence_LateFailureLeavesNoGap, a plan that is never applied in TestApply_AssignsSequenceNumbers, TestHistoryRestore_DeletedEntityKeepsItsSequenceNumber and the store test PassesAnImportedBlockInOneScan. The other write paths share the manager check and were verified by hand.
status: addressed
---
