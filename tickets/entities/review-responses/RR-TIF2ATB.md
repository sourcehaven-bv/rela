---
id: RR-TIF2ATB
type: review-response
title: Project under a system read path is fully exposed
finding: CheckProjectNotExposed ignores /usr, /bin, /lib*; a project under /usr/local is readable by every converter (pre-existing).
severity: minor
reason: Pre-existing and independent of this change; proposed as a follow-up.
status: deferred
---
