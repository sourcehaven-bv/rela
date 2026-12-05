---
id: RR-GKUI5SK
type: review-response
title: Jobs run without lifetime or timeout
finding: Each job used context.Background with no deadline; nothing tied jobs to App shutdown.
severity: critical
resolution: runContext ends at jobMaxDuration (30 min) or when the App stops (StopWatching stops the jobs); TestCommandJobs_StopEndsJobs.
status: addressed
---
