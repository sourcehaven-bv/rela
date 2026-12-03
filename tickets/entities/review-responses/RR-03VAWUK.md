---
id: RR-03VAWUK
type: review-response
title: 'Env principal and ungated commands confined'
finding: 'Env principal resolver and ungated command authorizer could be reused by a network host.'
severity: significant
resolution: 'Design: only internal/localproject references them (archguard allowlist); OpenLocal requires PrepareProcess.'
status: addressed
---
