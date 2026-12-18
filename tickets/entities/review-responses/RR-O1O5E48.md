---
id: RR-O1O5E48
type: review-response
title: CaptureSpec.Shot copies fields by hand
finding: A new Shot field could be silently dropped.
severity: minor
resolution: CaptureSpec now embeds doccapture.Shot, so there is no copy to forget (this also clears the archplan duplicate-type finding).
status: addressed
---
