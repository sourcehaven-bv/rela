---
id: BUGA-2O2AQI0
type: bug-analysis-checklist
title: 'Analysis: Search structured filters and sort: match hidden field values'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Reproduction

- [x] Search can select or order results by hidden properties.

## Root Cause

- [x] Search can select or order results by hidden properties. Both position and page queries use structured terms. Store planning and fallback evaluate the terms before response redaction. Only list parameters went through the every-row field gate. Search tests covered hidden free text without the equivalent structured terms.

## Fix Planning

- [x] Gate structured filters and sorts at the search and position boundaries. Test visible and hidden fields on both paths.
