---
id: RR-8VZP86F
type: review-response
title: hasUnreadFace counts globally read faces as unread
finding: httpapi hasUnreadFace tested read.AllowAll so a global face became a possibly hidden face under the new Query shape and added a policy-only judgement.
severity: minor
resolution: hasUnreadFace now asks read.ReadsEveryRow(face).
status: addressed
---
