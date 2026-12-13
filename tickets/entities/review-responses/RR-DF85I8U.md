---
id: RR-DF85I8U
type: review-response
title: A collapsed save can inherit the wrong proposer
finding: A token that stays unhandled after a final failure would pass its proposal to a later direct save.
severity: significant
resolution: A save never inherits. A run names the latest save, by its changeset id when it belongs to another proposal, or nobody when it was direct.
status: addressed
---
