---
id: RR-YCB25EG
type: review-response
title: cursor is not refused with group_by
finding: The grouped branch ignores a cursor so a live path would replay something else.
severity: minor
resolution: parseLivePath refuses cursor with group_by; test row added.
status: addressed
---
