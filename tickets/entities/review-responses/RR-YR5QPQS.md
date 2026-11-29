---
id: RR-YR5QPQS
type: review-response
title: TestNew_WithPileStore does not close svc
finding: The new test does not call svc.Close.
severity: nit
reason: Consistent with the other tests in the file; the fixture holds no external resources.
status: wont-fix
---
