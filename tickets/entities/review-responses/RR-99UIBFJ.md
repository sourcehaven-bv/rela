---
id: RR-99UIBFJ
type: review-response
title: Traversals into a row-scoped type are refused
finding: traversal.go refuses any Query.Any; a row-scoped global role turns AllowAll into Any, so related() hops into the type and flow runs over it stop working (fail closed).
severity: minor
resolution: TKT-ZG35Z05 folds the branches of the read into the traversal.
reason: A traversal into a conditionally read type matches nothing, which is the safe direction. The guide says so. Support is a follow-up.
status: addressed
---
