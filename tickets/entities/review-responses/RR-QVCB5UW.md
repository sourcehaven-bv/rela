---
id: RR-QVCB5UW
type: review-response
title: 'AuthorizeProposal ignored unmatched_principal: reject'
finding: A verified principal without a user entity could have proposed although its writes are rejected.
severity: minor
resolution: 'AuthorizeProposal applies the same refusal. Test: TestAuthorizeProposal_UnmatchedPrincipal.'
status: addressed
---
