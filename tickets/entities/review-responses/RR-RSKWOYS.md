---
id: RR-RSKWOYS
type: review-response
title: Integrity check at EOF served tampered bytes
finding: 'Design: verifying SHA-256 at EOF lets the HTTP handler stream a tampered body before the error.'
severity: significant
resolution: Objects are read whole (bounded by the 64 MiB cap), verified, then returned; mismatch returns ErrObjectIntegrity and no bytes.
status: addressed
---
