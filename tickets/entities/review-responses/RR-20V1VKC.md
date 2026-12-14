---
id: RR-20V1VKC
type: review-response
title: No query plan test for a gated endpoint
finding: Nested gates double the statement, and no test covered the plan.
severity: minor
resolution: The bound is stated at rivalGate. The inbound plan test also runs with a gate of two branches and still uses the index.
status: addressed
---
