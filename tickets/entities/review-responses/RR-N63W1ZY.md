---
id: RR-N63W1ZY
type: review-response
title: Adding a row saves an empty row at once
finding: With autosave an empty row would be saved immediately.
severity: minor
reason: The detail view edits rows as a draft committed on leave, so Add does not save. Required cells are soft, so a saved empty row gives a warning at its row, not a refusal.
status: wont-fix
---
