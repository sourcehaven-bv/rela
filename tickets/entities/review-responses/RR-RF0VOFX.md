---
id: RR-RF0VOFX
type: review-response
title: 'Design: Copy with to: new <type> creates an entity without a number'
finding: 'applyCopy calls CreateEntity directly, not createCore, so a copy that creates an entity would leave the number empty. A fields: or set: mapping could also write it.'
severity: significant
resolution: The plan assigns in applyCopy when it creates the target and refuses the property as a copy target at load.
status: addressed
---
