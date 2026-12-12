---
id: RR-S2V2AC8
type: review-response
title: No compile-time check that Declarative satisfies faceReadGate
finding: faceGateOf finds the gate by type assertion; a renamed method would silently make every row readable.
severity: minor
resolution: var _ faceReadGate = (*acl.Declarative)(nil) in manager.go.
status: addressed
---
