---
id: RR-SE044TF
type: review-response
title: Faced driver in an incoming collection answers 409
finding: For a content-scoped relation from a faced driver, membershipKey uses the implicit face, so a join answers ErrRelationFaceRequired (409).
severity: minor
reason: 'Pre-existing: the old code answered 409 here too. Out of scope for the refused-join answer; the guide''s claim covers refusals, not a missing face.'
status: deferred
---
