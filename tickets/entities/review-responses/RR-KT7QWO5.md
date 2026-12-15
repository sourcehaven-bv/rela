---
id: RR-KT7QWO5
type: review-response
title: On-create automations would overrule relation triggers
finding: Automations ran after the commit and triggers before it, so the end state differed from ordinary writes.
severity: significant
resolution: 'Design: the values of on-create automations are written directly after each create, in the transaction.'
status: addressed
---
