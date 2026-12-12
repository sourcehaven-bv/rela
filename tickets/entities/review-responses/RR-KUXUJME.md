---
id: RR-KUXUJME
type: review-response
title: answerOne mutates through a value receiver
finding: func (a Answers) answerOne writes a.bySpec.
severity: nit
resolution: answerOne is now a plain function taking the bySpec map.
status: addressed
---
