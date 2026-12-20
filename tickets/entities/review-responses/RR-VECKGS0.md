---
id: RR-VECKGS0
type: review-response
title: Renumber order-key check could race with the manager
finding: The handler decided from its own sibling snapshot whether a renumber follows, so a concurrent sibling change let the manager renumber on the data-entry handle without the order-key check.
severity: significant
resolution: checkOrderKeyMeta runs inside the manager's plan on every handle for a renumber and a move; the handler check stays as an early 403; TestRenumberAfterUpdate_DataEntryHandleJudgesOrderKey.
status: addressed
---
