---
id: RR-E2J2ZJ8
type: review-response
title: Empty values and repeated keys split replay keys
finding: Empty filter or q values and a repeated root give distinct URLs for one answer.
severity: minor
resolution: liveGanttQuery drops empty values and trims q and refuses repeated keys. Equal requests rebuild one URL.
status: addressed
---
