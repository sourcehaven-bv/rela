---
id: RR-2C26P6C
type: review-response
title: Moved row re-inserts a row someone else removed
finding: A reorder is sent as remove+insert of the moved row. If another user removed that row meanwhile, the remove fails with invalid_row_op; the plan must not silently re-add it.
severity: minor
resolution: Remove ops for a moved row run first and fail with 422 when the row is gone, which takes the invalid_row_op re-read path. No silent re-add.
status: addressed
---
