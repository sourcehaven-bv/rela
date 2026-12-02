---
id: RR-0QMQ2W1
type: review-response
title: LCS fallback heavy on very large single units
finding: A large changed code block runs up to 2M DP cells per pair.
severity: minor
reason: Bounded by MAX_LCS_CELLS; line-first diff of code blocks is a separate improvement.
status: deferred
---
