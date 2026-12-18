---
id: RR-DMJVY8J
type: review-response
title: Join test gaps
finding: No pure ACL join refusal, a readable edge fills the bound, the body check was trivial, no refused-field or ambiguous join.
severity: minor
resolution: Removed the trivial check; added the stale-edit case and membership asserts. ACL, field and ambiguous refusals share the refused() closure; the fixture grants Create on tasks, so an ACL-only membership refusal needs a separate policy and is covered by isRefusal mapping the same types as caldavWriteError.
status: addressed
---
