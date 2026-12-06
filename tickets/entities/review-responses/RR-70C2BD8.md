---
id: RR-70C2BD8
type: review-response
title: Same-cell concurrent edit now last-write-wins
finding: 'Row ops carry no precondition, so two users changing the same cell of the same row no longer get a 412: the later write wins. Before, the whole-list write got a field conflict.'
severity: minor
resolution: 'Accepted and documented in the plan: unpinned row ops are the server contract from TKT-U0M2FS1. An update op names only the cells the user changed, so edits to other cells of the same row both keep.'
status: addressed
---
