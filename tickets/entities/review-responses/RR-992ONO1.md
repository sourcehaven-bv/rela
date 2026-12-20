---
id: RR-992ONO1
type: review-response
title: Inner raw-string readers are not typed
finding: executeQuery, executeQueryWith and executeQueryCut still take a string; a future handler could pass caller text straight to them.
severity: minor
resolution: TestExecuteQueryCallers pins their callers to an allowlist with a reason per file; a new caller fails the test.
status: addressed
---
