---
id: RR-QQYUPY8
type: review-response
title: 'Design: per-request fields in row hash'
finding: A row carrying per-request values would resend each round.
severity: minor
resolution: Hash the raw row bytes as served; test that an idle replay yields no frame.
status: addressed
---
