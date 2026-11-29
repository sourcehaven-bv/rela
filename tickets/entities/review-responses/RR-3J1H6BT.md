---
id: RR-3J1H6BT
type: review-response
title: "Build dependencies are not pinned"
finding: "site/requirements.txt allows a range with no hashes."
severity: minor
reason: "A hashed lock file for the docs build is a follow-up; the actions are pinned the same way as ci.yml."
status: deferred
---
