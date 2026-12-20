---
id: RR-VKQA23R
type: review-response
title: relationEdgeView took a flag and an ignored row
finding: A boolean plus an ignored served parameter invited passing the target row again.
severity: minor
resolution: relationEdgeView is gone; callers pass the resolved source row to relationView.
status: addressed
---
