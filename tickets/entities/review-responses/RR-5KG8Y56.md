---
id: RR-5KG8Y56
type: review-response
title: TOCTOU between AuthorizeUpdate and the write
finding: A concurrent change of the condition property can land between the early grant and the write. Recheck the condition on the raw stored row inside the write.
severity: minor
resolution: Updates, deletes, soft deletes and renames are authorized again inside the transaction (rowGrantCheck, forgetRowDependent). TestRowGrants_RecheckedInTx.
status: addressed
---
