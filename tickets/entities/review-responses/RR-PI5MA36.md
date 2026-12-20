---
id: RR-PI5MA36
type: review-response
title: time.Time dates diverge between paths
finding: An unquoted YAML date (time.Time) matches a pushed range but the Go path formats it with %v and drops it.
severity: significant
resolution: The Go path reads a default-format date through store.CalendarDay (orderedFilterText); TestListPushdown_DateRangeMatchesGoPath seeds time.Time values.
status: addressed
---
