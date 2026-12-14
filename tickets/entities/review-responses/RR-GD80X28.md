---
id: RR-GD80X28
type: review-response
title: A refused CalDAV join on an edit answers 403
finding: updateFromTodo does not know FieldWriteError from attachToDriver, and clients keep a 403 edit forever.
severity: significant
resolution: It answers with refusedWriteResponse, as for an ACL refusal.
status: addressed
---
