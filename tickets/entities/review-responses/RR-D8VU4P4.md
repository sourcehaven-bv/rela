---
id: RR-D8VU4P4
type: review-response
title: Go-path grouped reads have no budget test
finding: The relation-key path and non-count summaries had no storetest.Counting test.
severity: significant
resolution: TestQueryBudget_GroupedGoPathCallsAreConstant asserts the same store calls at 10 and 50 tickets for a sum summary and a relation key (rows are accepted debt under TKT-5SXPBL1).
status: addressed
---
