---
id: RR-WDX96AS
type: review-response
title: Stale race comment, local recipe and timeout
finding: A comment in ci.yml and just test-postgres no longer matched the job, and the whole-package runs had no longer timeout.
severity: minor
resolution: The comment and the recipe match the job. The runs use -timeout 20m.
status: addressed
---
