---
id: RR-W7CP8G1
type: review-response
title: Accept has no safe order between op claim and apply
finding: DecideOps runs in its own transaction; claiming first needs compensation and applying first lets two reviewers both apply.
severity: critical
resolution: 'Three-step claim: ClaimOps (pending to applying with token and expiry), CompleteOps, ReleaseOps; a crash re-applies, and the apply is idempotent (pinned in TKT-DIQO7D9).'
status: addressed
---
