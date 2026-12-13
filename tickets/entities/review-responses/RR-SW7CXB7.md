---
id: RR-SW7CXB7
type: review-response
title: Guard verdict depends on caller visibility
finding: 'Gated reads make the rule mean different things per principal: hidden when: properties never match, hidden then: properties always fail, relations: counts only visible edges.'
severity: significant
resolution: 'Decision recorded: the rule runs gated because the refusal must name entities and only readable ones may be named. Docs tell operators to write guard rules on properties and relations every holder of the copy permission can read.'
status: addressed
---
