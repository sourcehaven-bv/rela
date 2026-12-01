---
id: RR-W65ADMX
type: review-response
title: Raw values must stay one line
finding: A flattened ValueRaw run through htmlmd could in theory gain line breaks and forge a heading in append_section.
severity: significant
resolution: Sanitise after FlattenToLine and flatten the result again.
status: addressed
---
