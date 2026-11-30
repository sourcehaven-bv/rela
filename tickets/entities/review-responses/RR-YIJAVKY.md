---
id: RR-YIJAVKY
type: review-response
title: Partial builtins conflicts leave dead config
finding: 'The plan rejects hidden:/permission: on a placed row but not hidden_on_phone:, which would then do nothing because the pinned row never renders.'
severity: minor
resolution: 'Reject any builtins: entry for a row the same tree places; the message says to set permission: on the navigation entry instead.'
status: addressed
---
