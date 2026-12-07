---
id: RR-NI0DQQ9
type: review-response
title: Lock key expression duplicated
finding: The collector and the test copied lockObject's key expression, so a change to it would not fail the test.
severity: minor
resolution: objectLockArgs builds the key for both writer and collector; the test locks through lockObject via export_test.go.
status: addressed
---
