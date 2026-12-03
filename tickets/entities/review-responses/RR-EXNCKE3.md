---
id: RR-EXNCKE3
type: review-response
title: A round can outlive the credential expiry
finding: Rounds ran to completion past the JWT expiry and the loopback ignored credentialExpiry.
severity: minor
resolution: requireAPIEdge refuses an expired credential; the watch loop context has a deadline at the expiry and cancels the round.
status: addressed
---
