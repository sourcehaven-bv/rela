---
id: RR-CQLB2W3
type: review-response
title: Pending-rename test asserts no id and passes before the fix
finding: assert.Len did not say which id is held; it pins existing behaviour.
severity: minor
resolution: Renamed to TestProposalSweep_KeepsAPendingRename; asserts N-9 on stores with RetiredIDs and N-1 otherwise, ticking to just under the wait.
status: addressed
---
