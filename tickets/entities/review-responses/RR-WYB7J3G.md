---
id: RR-WYB7J3G
type: review-response
title: Ruleset still requires E2E and Frontend
finding: The develop ruleset lists E2E and Frontend as required checks; both jobs are removed so the merge queue would wait forever.
severity: critical
reason: Required status checks live in the repository ruleset and not in this branch. A code change cannot fix them. The repository owner must remove the E2E and Frontend contexts and add Headless Server before this pull request can merge. The pull request description says so.
status: deferred
---
