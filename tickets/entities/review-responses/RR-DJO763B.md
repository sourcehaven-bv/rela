---
id: RR-DJO763B
type: review-response
title: One schedule can block all other proposers
finding: Schedules without run_as share one identity and its cap, and for_each can fill the store.
severity: significant
resolution: The identity of a schedule includes its task. for_each is refused in proposal mode. The caps are checked before the script runs.
status: addressed
---
