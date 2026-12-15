---
id: RR-35A48AI
type: review-response
title: 'A limit on wildcards counts words of the index'
finding: 'The index also holds words of rows the caller may not read, so a refusal can depend on them.'
severity: critical
resolution: 'The count is removed. The rules look at the search text only, before the index is read. The index search also had a cap on the hits before the ACL; it now returns every hit. Pinned by TestSearch_RefusalDoesNotDependOnHiddenRows, TestIndex_SearchLimits and TestIndex_SearchAdmitsEveryHit. The count was never released.'
status: addressed
---
