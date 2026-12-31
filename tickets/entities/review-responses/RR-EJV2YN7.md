---
id: RR-EJV2YN7
type: review-response
title: 'Design: No store query exists to find the highest number of a period'
finding: The graph query has no prefix operator and leaves out soft-deleted rows. Listing the type would read it all under the write lock.
severity: significant
resolution: The plan adds HighestSequenceValue with a prefix and suffix, in SQL on postgres and sqlite, with a budget test.
status: addressed
---
