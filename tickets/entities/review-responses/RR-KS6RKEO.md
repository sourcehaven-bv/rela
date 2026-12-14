---
id: RR-KS6RKEO
type: review-response
title: A proposal can store content that was purged while it was made
finding: A script's changes are stored at its end. A purge in between finds nothing, and the erased content is stored afterwards.
severity: significant
resolution: 'The writer plans every change again after the append. It refuses a change whose row is gone.'
status: addressed
---
