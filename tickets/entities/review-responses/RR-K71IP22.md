---
id: RR-K71IP22
type: review-response
title: Fake FromSubject branch unasserted
finding: The FromSubject branch in the engine_test fake output is not asserted by any engine test.
severity: nit
reason: The engine passes Relate through unchanged; the appbuild test covers the real Outputs implementation.
status: wont-fix
---
