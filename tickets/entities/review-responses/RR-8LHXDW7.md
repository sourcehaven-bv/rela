---
id: RR-8LHXDW7
type: review-response
title: Face and world narrowing not covered by ReadQuery alone
finding: FaceIn from rqr.Faces, InWorld and the withheld check are stamped outside rqr.Query; an AllowAll part built naively serves draft rows. The shared template must be copied before stamping.
severity: significant
resolution: 'Moot for a new builder since parts reuse scopedQuery/planListPushdown per type. Extract their shared verdict switch into one helper both call. Test: face-scoped global grant on one type plus a world excluding a row of each type; assert rows and total.'
status: addressed
---
