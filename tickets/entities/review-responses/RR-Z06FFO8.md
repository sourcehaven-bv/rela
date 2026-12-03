---
id: RR-Z06FFO8
type: review-response
title: Scan sees only what the dependency graph records
finding: If the dependency graph misses an ecosystem, the scan finds no change and passes.
severity: minor
reason: Dependency graph and Dependabot alerts are enabled for the repo; the cooldown and CI still apply.
status: wont-fix
---
