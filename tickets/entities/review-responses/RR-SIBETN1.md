---
id: RR-SIBETN1
type: review-response
title: Refusal table tested the allowlist against itself
finding: TestWriteWriteRefused_RefusalsStay422 is built from the types isWriteRefusal accepts, so it cannot find a forgotten refusal.
severity: minor
resolution: Handler-level tests now drive real manager refusals through the HTTP routes.
status: addressed
---
