---
id: RR-G2XGIJM
type: review-response
title: 'when: evaluation error sent as a precondition refusal'
finding: 'transitions applyMove wrapped a failed when: evaluation (which can be a store error from related(...)) in ErrPreconditionFailed, which the classifier accepts, so the store text reached the client.'
severity: significant
resolution: 'applyMove logs a failed when: evaluation and returns ErrPreconditionFailed with a fixed text, so the move stays refused and the verdict class is unchanged, but the cause (possibly a store error) no longer reaches a client (TestEnforceUpdate_RelatedBindErrorFailsClosed).'
status: addressed
---
