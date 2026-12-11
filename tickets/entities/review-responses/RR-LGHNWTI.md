---
id: RR-LGHNWTI
type: review-response
title: Region selectors belong to the UI
finding: The region-name to CSS-selector table describes the SPA's markup, so it must move with the UI; rela should keep only the names.
severity: significant
resolution: doccapture.RegionNames holds the names; the selector table and selectorFor live in internal/docscapture; TestRegionsMatchVocabulary pins both directions.
status: addressed
---
