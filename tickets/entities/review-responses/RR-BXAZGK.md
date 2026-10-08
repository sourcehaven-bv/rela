---
id: RR-BXAZGK
type: review-response
title: .agents/* no longer ignores nested .agents directories
finding: A pattern with a slash is anchored; frontend/.agents/ became committable.
severity: significant
resolution: Restored .agents/ at any depth and re-included only /.agents/rules/ with anchored patterns; verified with git check-ignore.
status: addressed
---
