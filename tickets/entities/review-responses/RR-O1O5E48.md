---
id: RR-O1O5E48
type: review-response
title: CaptureSpec.Shot copies fields by hand
finding: A new Shot field could be silently dropped.
severity: minor
resolution: TestCaptureSpecShotCopiesEveryField sets every Shot field on a CaptureSpec by reflection and checks the copy.
status: addressed
---
