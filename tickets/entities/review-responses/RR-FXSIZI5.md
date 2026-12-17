---
id: RR-FXSIZI5
type: review-response
title: Only Append checks the owner of a changeset
finding: Transition takes no proposer, and Append answers a foreign and a missing changeset differently.
severity: significant
resolution: 'Every write matches the identity and answers ErrNotFound for a foreign and a missing changeset. The writer checks the owner on reads.'
status: addressed
---
