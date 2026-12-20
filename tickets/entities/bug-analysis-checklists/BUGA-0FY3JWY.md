---
id: BUGA-0FY3JWY
type: bug-analysis-checklist
title: 'Analysis: CLI rename runs without a principal'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] An ID rename can lose the CLI audit identity.

## Root Cause

- [x] The command created a fresh background context.

## Fix Planning

- [x] Test a manual ID rename with an asserted job identity through the CLI.
