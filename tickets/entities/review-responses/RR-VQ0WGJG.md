---
id: RR-VQ0WGJG
type: review-response
title: 'Security review: on_change clear deletes relations the reviewer has not seen'
finding: Moving or removing a relation clears relations that are scoped to it. The apply deleted those without telling the reviewer.
severity: significant
resolution: The apply fails with a ClearsError that names the clears the reviewer may see, until they are listed in ApplyRequest.Clears. Tested in TestApply_ScopeClears.
status: addressed
---
