---
id: RR-J01ALOK
type: review-response
title: 'Catch the identity binder by shape'
finding: 'The binder is a bare func type that names no internal type.'
severity: critical
resolution: 'Test 2 fails on any exported func type, field, param or result in the pkg closure identical to func(context.Context) (context.Context, error).'
status: addressed
---
