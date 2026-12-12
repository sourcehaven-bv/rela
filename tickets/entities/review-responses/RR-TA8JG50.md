---
id: RR-TA8JG50
type: review-response
title: rela validate bypasses the injected filesystem
finding: The check reads the host disk directly and adds a projectsetup -> transform dependency.
severity: minor
resolution: Godoc states why the host disk is the right answer\; the dependency is recorded in .go-arch-lint.yml.
status: addressed
---
