---
id: RR-39MHWOQ
type: review-response
title: Runtime test comment overstates what it checks
finding: TestFlowEngine_CreateRelatesFromSubject said the edge is written as run_as, which the test does not assert; it has no refusal case.
severity: minor
resolution: Comment narrowed to what the test asserts. The refusal and retry path is shared with relate from new and is covered by the existing flowengine retry tests.
status: addressed
---
