---
id: RR-KDZYKV1
type: review-response
title: Re-PUT resets every kept delta sub
finding: A whole-set re-PUT replayed and reset every kept delta subscription.
severity: significant
resolution: replace keeps a delta sub's sent rows with no reset; docs tell a client to use a new key for a fresh reset; TestLiveDelta_ReplaceKeepsOrResets.
status: addressed
---
