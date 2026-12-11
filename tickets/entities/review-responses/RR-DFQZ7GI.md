---
id: RR-DFQZ7GI
type: review-response
title: Schema state loaded more than once per request
finding: multiTypeListPage called listPage, which loads p.schema() per type, and the merge loaded it again; a reload mid-request could serve a type without its condition.
severity: significant
resolution: The handler's captured state is passed to multiTypeListPage and to the new listPageIn for every type and is used for the merge. Helpers below listPageIn keep their existing reads, as on single-type lists.
status: addressed
---
