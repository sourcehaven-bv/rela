---
id: RR-5DP4VRK
type: review-response
title: Message test is an internal test
finding: package schema rather than schema_test.
severity: nit
reason: It tests one exported method with struct literals; an external package would only add the schema. prefix.
status: wont-fix
---
