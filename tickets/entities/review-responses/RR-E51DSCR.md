---
id: RR-E51DSCR
type: review-response
title: latest dist-tag can regress on a late rerun
finding: Publishing an older version after a newer one moves latest back.
severity: minor
reason: Tags are cut in order and a rerun skips an existing version; the case needs a never-published old version. Accepted and recorded as residual risk.
status: wont-fix
---
