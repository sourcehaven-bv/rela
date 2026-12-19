---
id: RR-6Z3UC1P
type: review-response
title: No test covers repeated sweeps in the leader
finding: Removing the sweep call left the tests green.
severity: significant
resolution: The sweep has its own ticker with a test hook. TestProposalSweep_RepeatsInTheLeader and TestProposalSweep_ForgetsOnANewLead.
status: addressed
---
