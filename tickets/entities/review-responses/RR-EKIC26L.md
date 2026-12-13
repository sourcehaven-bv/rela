---
id: RR-EKIC26L
type: review-response
title: Trigger tokens kept the proposer's name for good
finding: The token of a background job held the proposer and was never deleted, so a purge of the entity left the name behind.
severity: significant
resolution: The token holds the changeset id only. The payload names the proposer, and a run for a later save names the changeset alone. A test checks that no name is stored.
status: addressed
---
