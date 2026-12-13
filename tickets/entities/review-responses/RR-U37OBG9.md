---
id: RR-U37OBG9
type: review-response
title: 'Claim check: CI does not run the apply tests on SQLite and Postgres'
finding: The CI jobs for both databases run only the tests named TestConcurrency_ in this package.
severity: significant
resolution: The filter also runs TestApply_.
status: addressed
---
