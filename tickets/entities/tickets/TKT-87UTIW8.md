---
id: TKT-87UTIW8
type: ticket
title: Guard the UI module boundary on pkg/
kind: chore
priority: medium
effort: s
started: "2026-12-01"
status: in-progress
---

## Description

Add archguard tests so the code that moves to the UI module
(internal/dataentry/**, cmd/rela-desktop) imports only pkg/** from rela, and so
pkg/ signatures never name store, acl, visibility, tracer, search, entitymanager
or appbuild types. Stacks on TKT-DG68Y7I (DEC-QN21QLD).
