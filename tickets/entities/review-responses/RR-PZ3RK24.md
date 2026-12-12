---
id: RR-PZ3RK24
type: review-response
title: 'Design: about target on a faced type'
finding: The relation head has no face; pushing every face duplicates items and picks faces without author intent.
severity: critical
resolution: 'about: target pushes every stored row of the target (RecipientFinder.Rows), so no bare ref is needed. Each row is gated by the recipient''s own read on the pile. The docs say every stored state goes on the pile.'
status: addressed
---
