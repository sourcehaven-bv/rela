---
id: RR-9XGUF0W
type: review-response
title: Header mode does not refuse anonymous callers by itself
finding: Plan and ticket said JWT and header modes refuse anonymous callers at the edge; header mode refuses only with a declarative ACL. The refusal test covered JWT only.
severity: significant
resolution: Reworded to JWT mode and any mode with a declarative ACL; the refusal test is table-driven over both.
status: addressed
---
