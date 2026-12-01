---
id: TKT-DG68Y7I
type: ticket
title: Add pkg/relaapp for the desktop host
kind: enhancement
priority: medium
effort: l
started: "2026-12-01"
status: in-progress
---

## Description

Add pkg/relaapp (OpenLocal, LocalProject, Settings, Notices),
pkg/relaapp/document and pkg/relaapp/gitclone, and make cmd/rela-desktop import
only pkg/** and internal/dataentry/**. Second part of the split in DEC-QN21QLD;
stacks on TKT-L58NKHL.

## Acceptance

- cmd/rela-desktop non-test code imports no rela internal package except internal/dataentry/**.
- relaserver never calls OpenLocal (archguard test).
- Desktop behaviour unchanged.
