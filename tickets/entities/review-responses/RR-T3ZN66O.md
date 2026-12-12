---
id: RR-T3ZN66O
type: review-response
title: Export wiring has no httpapi test
finding: No httpapi test runs an export with sandbox.read.
severity: nit
resolution: TKT-PQSSJ37 adds httpapi export tests with sandbox.read.
reason: The engine tests cover resolution and the sandbox\; a broken root fails closed. Covered by a follow-up if export wiring changes.
status: addressed
---
