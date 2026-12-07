---
id: RR-F5XSUK1
type: review-response
title: Client exec_id can replace a job's cancel entry
finding: A caller holding a job id could send exec_id=job-<id> and replace the job's runningCommands entry.
severity: minor
resolution: The stream route ignores client exec ids with the job prefix (jobExecPrefix).
status: addressed
---
