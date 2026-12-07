---
id: RR-EMXOK7S
type: review-response
title: Refused writes wake
finding: Wakes were deferred unconditionally, so a denied caller could force rounds.
severity: significant
resolution: Services wake only when the write's error is nil; MarkOpened wakes only when it marked a pile.
status: addressed
---
