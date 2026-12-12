---
id: RR-Y4Y9SH4
type: review-response
title: Checks only inspect the entry string, not its subtree
finding: 'A bound directory exposes everything below it: a nested .git, .env, .rela or a nested rela project.'
severity: significant
resolution: Entries must lie under templates/; each run walks the bound tree (capped) and refuses dot-named descendants and nested project markers.
status: addressed
---
