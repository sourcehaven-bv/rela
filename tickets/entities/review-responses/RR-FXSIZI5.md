---
id: RR-FXSIZI5
type: review-response
title: Only Append checks the owner of a changeset
finding: Transition takes no proposer, and Append answers a foreign and a missing changeset differently.
severity: significant
resolution: Every proposer method matches the identity and answers ErrNotFound for both.
status: addressed
---
