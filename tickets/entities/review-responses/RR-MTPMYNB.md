---
id: RR-MTPMYNB
type: review-response
title: Raw values must stay one line
finding: A flattened ValueRaw run through htmlmd could in theory gain line breaks and forge a heading in append_section.
severity: significant
resolution: Values are still flattened before interpolation. The whole body is sanitised afterwards; htmlmd keeps paragraphs as paragraphs, so a flattened value cannot become a heading.
status: addressed
---
