---
id: RR-G0I4QY0
type: review-response
title: Roll-up properties as group keys
finding: A roll-up property is computed per reader and is not in properties JSON; the store cannot group by it and the Go path only computes roll-ups a filter or sort names.
severity: significant
resolution: 'Plan: group_by on a roll-up property is refused with 400 (not string-shaped stored).'
status: addressed
---
