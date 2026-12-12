---
id: RR-75ZHZIG
type: review-response
title: Denylist of data directories must track every data location
finding: entities, relations, attachments, records and future data dirs would each need listing; records is not even a project constant.
severity: significant
resolution: 'Replaced the denylist with an allowlist: every entry lies under templates/.'
status: addressed
---
