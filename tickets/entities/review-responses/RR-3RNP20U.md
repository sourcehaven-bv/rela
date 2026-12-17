---
id: RR-3RNP20U
type: review-response
title: An erasure cannot find all changesets of a person
finding: The proposer identity is a hash over user, tool, type, scopes and task, and PurgeProposer matches one hash.
severity: significant
resolution: The changeset has a separate key per user, and the purge uses that.
status: addressed
---
