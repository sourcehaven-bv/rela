---
id: RR-VE8BNBH
type: review-response
title: Summary ACL test uses a fake resolver
finding: 'The visible: test hid the value on every row through a fake resolver; the plan claimed real-policy tests and row-gate coverage.'
severity: significant
resolution: 'TestListGroups_SummaryFoldsOutValuesAPolicyHides uses a real Declarative policy with a visible: when: grant hiding the value on one row of a group; the plan now says the row gate is the list pipeline''s, pinned by its own tests.'
status: addressed
---
