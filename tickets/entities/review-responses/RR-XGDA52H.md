---
id: RR-XGDA52H
type: review-response
title: 'Design: diff and marshal under c.mu'
finding: A drain that diffs and encodes under c.mu blocks commitRound.
severity: significant
resolution: takeChanged swaps the latest pointer under c.mu; diff and encoding run outside the lock; sent is touched only by the stream goroutine.
status: addressed
---
