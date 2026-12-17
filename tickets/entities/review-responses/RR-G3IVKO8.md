---
id: RR-G3IVKO8
type: review-response
title: Relation triggers skip rows created in the transaction
finding: On postgres the read check of the trigger source reads outside the transaction, so it drops the new row without an error. A check trigger would be bypassed.
severity: critical
resolution: 'Design: from the edge writes on, the ACL readers use the view of the transaction. An unreadable created source fails the apply.'
status: addressed
---
