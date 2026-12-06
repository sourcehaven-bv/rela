---
id: RR-KVJ5EII
type: review-response
title: Refusal test hangs instead of failing
finding: TestWatch_AnonymousRefusedWhereEventsRefuses would hang if the edge let the call through, and it passes on the old code too without saying so.
severity: minor
resolution: Requests use a 2 s timeout via anonymousStatus; the doc says the test pins the edge and held before the change.
status: addressed
---
