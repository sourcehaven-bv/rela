---
id: RR-O1ONSZE
type: review-response
title: Old approval could carry a later non-Dependabot push
finding: A push by someone else after the App approved would merge on the stale approval.
severity: critical
reason: Not reachable on this repository. The develop ruleset enables dismiss_stale_reviews_on_push and require_last_push_approval. A push by anyone other than Dependabot dismisses the App's approval, and the workflow skips that push, so the PR waits for a human approval before the merge queue takes it.
status: wont-fix
---
