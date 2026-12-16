---
id: RR-AKMSFAB
type: review-response
title: 'Claim check: a relation removed in the meantime is reported as applied'
finding: The transaction did not compare the relations to remove with what was judged.
severity: minor
resolution: A missing relation is judged again and reported as already gone. Tested in TestApply_RemovedMeanwhile.
status: addressed
---
