---
id: RR-6HCKDH0
type: review-response
title: Claim token stored in plaintext
finding: Get returned the claim token so any reader could complete ops
severity: significant
resolution: only the sha256 hash is stored and compared in constant time; test TokenIsNeverStored
status: addressed
---
