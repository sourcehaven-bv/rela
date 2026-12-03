---
id: RR-NZ7ZLAP
type: review-response
title: page and per_page are ambiguous with group_by
finding: The plan does not say what page/per_page mean on a grouped read. Silently ignoring page>1 returns page 1 and a client may think it paged.
severity: significant
resolution: 'Plan: a grouped read refuses page>1 and per_page with 400; sort still orders rows inside each group.'
status: addressed
---
