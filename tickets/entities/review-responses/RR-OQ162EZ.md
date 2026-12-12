---
id: RR-OQ162EZ
type: review-response
title: Test store wrappers bypassed by the batch call
finding: countingMatch, orderRecordingStore and failingMatchingIDsStore override MatchingFaces only; the embedded MatchingFacesBatch would skip their count, log or injected error.
severity: minor
resolution: Each wrapper now overrides MatchingFacesBatch through its own MatchingFaces or error.
status: addressed
---
