---
id: RR-JH8RXH4
type: review-response
title: Missing tests and wrong comments
finding: Transitions, row ops, faces, body patches and the new lock order had no test. The lock comment was wrong, the caller's audit duty was not in the code, and nothing pinned who may ask DecideProposal.
severity: minor
resolution: Tests added, also for the client ceiling, a read-only deployment, an unmatched principal, and Create against Append under the race detector. Comments corrected. TestProposalDecisionCallers pins the callers.
status: addressed
---
