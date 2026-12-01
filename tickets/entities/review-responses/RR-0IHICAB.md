---
id: RR-0IHICAB
type: review-response
title: Error ordering on write
finding: Relation pre-checks on an unreadable target would be an existence oracle.
severity: minor
resolution: The readability check runs first; CheckRelate and relation writes only run for readable targets.
status: addressed
---
