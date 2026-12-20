---
id: BUGA-M0EI9AH
type: bug-analysis-checklist
title: 'Analysis: command: documents render hidden fields and share a cache across principals'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] A command renderer receives fields hidden from the viewer.

## Root Cause

- [x] A command renderer receives fields hidden from the viewer. The command serializes the raw entry. The service reloads it after the route checks row access. The cache also hashes raw input shared across identities. Render tests covered document identity without comparing field visibility on the same row.

## Fix Planning

- [x] Use a gated reader, bind cache and concurrent renders to the visible input, and test two different readers.
