---
id: RR-N8F3A7Z
type: review-response
title: group_by must pass the field gate
finding: The plan relies on gateListQuery but listQueryProperties only returns filter and sort properties. Without adding group_by there the value-placement disclosure (T2) is open.
severity: significant
resolution: 'Plan: listQueryProperties returns each group_by property with use ''group by''; handler test AC4 covers it.'
status: addressed
---
