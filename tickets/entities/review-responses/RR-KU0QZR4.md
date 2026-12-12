---
id: RR-KU0QZR4
type: review-response
title: Success test bypassed the root wiring
finding: The helper overrode exportHandler.projectRoot, so a wrong production wiring still passed.
severity: significant
resolution: Set app.paths instead; a mutation that passes an empty root now fails the test.
status: addressed
---
