---
id: RR-K7UYLUY
type: review-response
title: 'Settings bound to its project'
finding: 'Settings could outlive a reopen.'
severity: significant
resolution: 'Design: Settings methods return ErrClosed after the parent closes; SaveFile reports reopen and never reopens itself.'
status: addressed
---
