---
id: RR-LCPXG9M
type: review-response
title: Disambiguate namespaced relations and keep handler size stable
finding: Qualified relation names may collide with bare steps. Two handler methods would exceed its current budget.
severity: significant
resolution: Resolve qualified names and reject ambiguous paths. Use package helpers for traversal.
status: addressed
---
