---
id: RR-5GMCVHC
type: review-response
title: Queued task could lose its mode
finding: The worker runs a job from its payload, so a job queued before a config change would run live.
severity: significant
resolution: The worker takes the stricter of the payload and the current task. A missing or unknown value without a current task proposes.
status: addressed
---
