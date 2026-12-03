---
id: TKT-SKGS5QL
type: ticket
title: Live delta mode for grouped list reads
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

A live list subscription may carry `group_by` and `per_group` (TKT-DHT6IZS), in
both modes. In delta mode the frame carries the changed rows, the order across
groups and, when a group changes, the head with `meta.groups` (each group key,
total and first ids). Slice G5 of the server-driven UI parity plan.
