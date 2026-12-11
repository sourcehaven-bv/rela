---
id: RR-5B4LUKK
type: review-response
title: Reuse depends on read committed
finding: Under repeatable read the reuse check could see a row deleted before the lock was granted.
severity: minor
resolution: Writers no longer reuse objects, so no read depends on isolation.
status: addressed
---
