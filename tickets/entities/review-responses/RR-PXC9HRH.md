---
id: RR-PXC9HRH
type: review-response
title: Rows include row-type entities mid-path
finding: The store judges Counts at an entity's first arrival only, so counting every row-type visit lists mid-path entities (e.g. [has-task, depends-on] lists the project's own tasks).
severity: significant
resolution: checkAnchorWalk refuses a path whose non-end segment reaches the row type (walkMidSegment); docs explain it. Tested in TestValidateEntityPages.
status: addressed
---
