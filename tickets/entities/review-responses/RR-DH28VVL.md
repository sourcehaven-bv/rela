---
id: RR-DH28VVL
type: review-response
title: Budget test lacks a scale-free check
finding: collection-reads.md asks for AssertScaleFree; the plan only counted calls.
severity: minor
resolution: TestRowGate_ScaleFree pads every type with owned rows; the fixture mixes relation-scoped and global types.
status: addressed
---
