---
id: RR-CLJ9MYK
type: review-response
title: Job memory unbounded overall
finding: Finished jobs were pruned only on add; no cap on kept jobs.
severity: significant
resolution: Kept jobs capped per identity (8) and overall (64), oldest finished first; pruned on read too; TestCommandJobs_KeptJobsAreBounded.
status: addressed
---
