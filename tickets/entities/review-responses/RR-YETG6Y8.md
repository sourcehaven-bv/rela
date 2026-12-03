---
id: RR-YETG6Y8
type: review-response
title: Loopback response differs from a real server
finding: Headers changed after WriteHeader leaked; 1xx became final; no Content-Type sniffing.
severity: minor
resolution: The recorder snapshots the header at WriteHeader, ignores 1xx and sniffs a missing Content-Type.
status: addressed
---
