---
id: RR-WLBLXPC
type: review-response
title: Rename and delete of the target vs full-set sync
finding: A full desired-set sync deletes re-keyed edges after a rename and tries to create edges to missing targets; reused ids would inherit links.
severity: significant
resolution: 'Sync is diff-based: unchanged cells never create or delete edges; only newly added ids are checked for existence and readability.'
status: addressed
---
