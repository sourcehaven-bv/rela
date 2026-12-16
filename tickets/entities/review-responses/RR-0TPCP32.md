---
id: RR-0TPCP32
type: review-response
title: Docs overstated client isolation
finding: The docs and a comment said changesets are kept apart per client, but the key has no client id.
severity: significant
resolution: Docs and comments say user, organization, principal type and scopes; a test checks scoped and bot tokens of one user in both directions.
status: addressed
---
