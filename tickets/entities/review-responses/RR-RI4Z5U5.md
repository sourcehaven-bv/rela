---
id: RR-RI4Z5U5
type: review-response
title: Copy review nits
finding: Duplicated conversion, recomputed sourceRaw, an inaccurate doc and an odd empty-face message.
severity: nit
resolution: ruleResultOf shared by CheckRuleFull and CheckEntity; readCopySource returns the raw flag; the Lua doc no longer claims to be the only write-path Lua; a rule with faces on a faceless from gets its own message.
status: addressed
---
