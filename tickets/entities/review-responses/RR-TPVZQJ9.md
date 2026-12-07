---
id: RR-TPVZQJ9
type: review-response
title: Schema loaded twice per read
finding: listRows validated summaries against one snapshot and listGroups loaded another; a missing type silently dropped summaries.
severity: minor
resolution: listGroups takes the Schema from listRows; a missing type is an errListLoad, not an omission.
status: addressed
---
