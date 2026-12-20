---
id: RR-ZAIVRZZ
type: review-response
title: The one-day wait restarts with the server on file projects
finding: The wait is kept in memory, so a daily restart means no erasure.
severity: minor
resolution: Documented on LongLook and in the design residuals; the hooks still erase at once.
status: addressed
---
