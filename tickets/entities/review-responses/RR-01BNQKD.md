---
id: RR-01BNQKD
type: review-response
title: End-to-end test is sqlite only
finding: No postgres variant of the end-to-end test.
severity: minor
reason: The new logic is in the backend-independent visibility layer; the existing Lua history end-to-end tests are sqlite-only too, and both backends pass the same version conformance suite.
status: wont-fix
---
