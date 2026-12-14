---
id: RR-T3LFZ3D
type: review-response
title: A planned id can be taken between Plan and Append
finding: A live create can take the id before the changeset store reserves it. The proposal can then never be accepted.
severity: minor
resolution: TKT-VZWBK1G, the only caller, must check the id after Append and plan again. The requirement is on that ticket.
status: addressed
---
