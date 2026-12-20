---
id: RR-L3UOLMR
type: review-response
title: Two one-day constants
finding: calendarDayLength and utcDay both exist.
severity: nit
reason: isDateShape tests shape only (PropIsDate accepts 2026-02-30), so it cannot call CalendarDay; the constants are package-private.
status: wont-fix
---
