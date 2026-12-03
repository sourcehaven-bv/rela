---
id: RR-B866BBH
type: review-response
title: Fake API drops the content token even with include_content
finding: rowVersions in the fake always drops content.
severity: nit
reason: The fake list refuses include_content (notImplemented), so no test can observe the difference.
status: wont-fix
---
