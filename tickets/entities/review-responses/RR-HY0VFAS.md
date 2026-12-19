---
id: RR-HY0VFAS
type: review-response
title: 'Design: no key for the live-value hash'
finding: The design keyed a hash of the live value like ClaimHash, but ClaimHash is unkeyed and the store has no secret; a value hash is a guessing oracle.
severity: significant
resolution: Dropped the value hash. A resolution stores the raw row version on the server; only the caller-view validator reaches the client.
status: addressed
---
