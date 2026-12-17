---
id: RR-8AAE0RM
type: review-response
title: A new run can be skipped as already proposed
finding: The key of a run comes from the last success. Without a task state, a new first run looks like a retry of the old one.
severity: significant
resolution: 'The task state keeps a random attempt id from the first run after a success until the next success.'
status: addressed
---
