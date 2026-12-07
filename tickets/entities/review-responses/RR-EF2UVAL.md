---
id: RR-EF2UVAL
type: review-response
title: One refused op discarded the whole batch
finding: A 422 invalid_row_op (an anchor or row someone else removed) re-read and replaced the field, losing the user's other valid row edits; it also re-read rows properties sent whole.
severity: significant
resolution: sendPatch now refetches once, prunes the ops with pruneRowOps (drops ops on gone rows, appends inserts whose anchor is gone) and retries. Only if that fails does it re-read, and only the properties sent as ops. Tests in rowOps.test.ts and useAutoSave.rows.test.ts.
status: addressed
---
