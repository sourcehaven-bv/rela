---
id: RR-87FPRUT
type: review-response
title: Timestamp strings in a date property diverge
finding: parseTemporal accepts RFC3339 strings that OrderDate rejects, so unmigrated data differs per path.
severity: significant
resolution: Both paths now read the stored date with store.CalendarDay; the ticket records the Go-path change for unmigrated values. Seeded in the new test.
status: addressed
---
