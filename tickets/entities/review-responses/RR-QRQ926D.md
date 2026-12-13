---
id: RR-QRQ926D
type: review-response
title: 'Code review: a refusal names the wrong change'
finding: A refused property was reported on every change of the row, and a broken relation rule on none.
severity: significant
resolution: foldedRow.blame maps the refused property to the changes that hold it, and relation rule errors name their entities. Tested in TestApply_BlamesTheRightOp and TestApply_JointRefusals.
status: addressed
---
