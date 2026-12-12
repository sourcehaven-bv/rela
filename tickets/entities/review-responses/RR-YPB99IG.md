---
id: RR-YPB99IG
type: review-response
title: relationRuleErrors is a new load error on upgrade
finding: A flows.yaml naming an inverse or a target-side entity on a relation rule used to load and now fails.
severity: significant
reason: Those rules never fired. The package policy is that a rule that would never fire is a load error (check.go doc); the message names the exact fix. In-tree projects validate.
status: wont-fix
---
