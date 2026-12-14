---
id: RR-LIONDSH
type: review-response
title: A18 reports dates as unset and says rows are hidden
finding: GetString is empty for a date decoded to a time, and a write-only condition does not hide rows.
severity: minor
resolution: The store counts the empty values and the text says the entry does not cover the rows. TestAuditUnsetRowGrants.
status: addressed
---
