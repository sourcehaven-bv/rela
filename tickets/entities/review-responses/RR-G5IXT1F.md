---
id: RR-G5IXT1F
type: review-response
title: CalDAV whole PUT refused under a fields block
finding: A CalDAV client resends the whole to-do, so the newly gated CalDAV write refused unchanged properties outside the block.
severity: significant
resolution: withoutUnchanged drops property writes, unsets and a body equal to the stored row before the gated patch. TestCalDAV_FieldsBlockGatesBody pins it.
status: addressed
---
