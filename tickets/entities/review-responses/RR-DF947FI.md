---
id: RR-DF947FI
type: review-response
title: 'Design: CalDAV DESCRIPTION edits bypass field grants'
finding: 'CalDAV updates patch through the ungated manager, so neither properties nor the body are checked against fields: grants.'
severity: significant
resolution: updateFromTodo writes through the app's field-gated patcher; a refusal is answered like other refused CalDAV writes (to-do served back unchanged). Documented in the Upgrading note.
status: addressed
---
