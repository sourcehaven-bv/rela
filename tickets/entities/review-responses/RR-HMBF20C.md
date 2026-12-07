---
id: RR-HMBF20C
type: review-response
title: Group order differs between store and Go paths
finding: A plain string property grouped byte-wise on the store path and by count on the Go path; stored empty strings and ties also differed.
severity: significant
resolution: Both paths order with sortBreakdown (the list-card comparator); TestSearchGroups_OrderIsTheSameOnBothPaths runs both paths.
status: addressed
---
