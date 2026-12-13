---
id: RR-DF85I8U
type: review-response
title: A collapsed save can inherit the wrong proposer
finding: A token that stays unhandled after a final failure would pass its proposal to a later direct save.
severity: significant
resolution: A save never inherits. A run names what the latest save had, or nobody.
status: addressed
---
