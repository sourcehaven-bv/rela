---
id: RR-Z9MQGWK
type: review-response
title: Failed write after the case-only rename leaves disk and index apart
finding: If the rewrite fails after the rename, the file sits under the new name while the index keeps the old id.
severity: significant
resolution: rewriteAs renames the file back when the write fails and joins any undo error. TestRenameFamily_CaseOnly_FailedWriteRenamesBack covers it.
status: addressed
---
