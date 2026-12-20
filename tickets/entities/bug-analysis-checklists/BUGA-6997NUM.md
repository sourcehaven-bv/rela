---
id: BUGA-6997NUM
type: bug-analysis-checklist
title: 'Analysis: IdP webhook principal is outside the reserved prefix'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] A request can name an IdP webhook principal.

## Root Cause

- [x] A request can name an IdP webhook principal. The receiver uses the unreserved webhook prefix. The request boundary reserves system and integration names. The IdP convention predates the shared webhook namespace. Tests treated the old name as a regular user.

## Fix Planning

- [x] Use reserved IdP identities and migrate legacy policy assignments on load. Verify the legacy name loses its assignment.
