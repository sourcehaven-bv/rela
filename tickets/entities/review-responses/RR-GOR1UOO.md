---
id: RR-GOR1UOO
type: review-response
title: Watch returns nil for every ending
finding: The UI cannot tell reconnect from stop.
severity: minor
resolution: Watch returns uihost.ErrWatchExpired and uihost.ErrWatchConfigChanged; nil only when ctx ends.
status: addressed
---
