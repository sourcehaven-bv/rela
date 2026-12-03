---
id: RR-7RGIO9D
type: review-response
title: 'ErrInUse for a locked document'
finding: 'A second open could not be told apart from a broken project.'
severity: significant
resolution: 'Design: relaapp.ErrInUse wraps the store lock error, also in document ops.'
status: addressed
---
