---
id: RR-NEJ8254
type: review-response
title: Grouped read row count is unbounded in product
finding: per_group 100 times 200 groups lets one request serialize 20000 rows.
severity: significant
resolution: groupSpecFor caps MaxGroups so PerGroup x MaxGroups <= 1000; TestGroupSpecFor_CapsRowsPerRead.
status: addressed
---
