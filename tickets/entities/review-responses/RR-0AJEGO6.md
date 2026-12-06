---
id: RR-0AJEGO6
type: review-response
title: Key prefix from current_schema instead of the attachments schema
finding: 'Code review: a search_path with an empty schema first gives different prefixes per role.'
severity: minor
resolution: blobSchema resolves the namespace of the attachments table; the lock hash uses the same schema.
status: addressed
---
