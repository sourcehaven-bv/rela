---
id: RR-MR8B9FU
type: review-response
title: historySchema duplicated in appbuild and httpapi
finding: Two identical nil-guard helpers.
severity: minor
reason: Visibility does not import metamodel; a four-line helper per wiring package is cheaper than a new dependency.
status: wont-fix
---
