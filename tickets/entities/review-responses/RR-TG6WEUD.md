---
id: RR-TG6WEUD
type: review-response
title: Trigger ACL judges readers and editors per type
finding: triggeracl readersCovered and editorMay credit a row-scoped role for every row; trigger cascades bypass the row ACL, so this check is the guard.
severity: significant
resolution: readersCovered counts a conditional reader of the created record and not a conditional reader of the source. A trigger may not set a property a condition reads.
status: addressed
---
