---
id: RR-J0XVA54
type: review-response
title: 'Design: faced types always fall back'
finding: Rows keyed by id collide when one id appears at several faces.
severity: significant
resolution: Rows are keyed by _self (the address, id@face for a faced row), id only when _self is absent; only a duplicate key falls back.
status: addressed
---
