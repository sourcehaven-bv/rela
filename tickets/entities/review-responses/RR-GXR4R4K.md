---
id: RR-GXR4R4K
type: review-response
title: Edge-only gate repeats the systemic cause
finding: searchPage, searchPosition and searchGroups took a raw string, so a new edge could skip the gate.
severity: significant
resolution: They take gatedSearchQuery, built only by gateSearchQuery (TestGatedSearchQuery_BuiltOnlyByTheGate); resolveScope's search branch takes it too.
status: addressed
---
