---
id: RR-M2ITALQ
type: review-response
title: Site build cannot fail on broken links
finding: mkdocs ran without --strict and not_found was info, so dead links from the renames built silently.
severity: significant
resolution: not_found is warn and CI and just site run mkdocs build --strict; the nine dead links it found are fixed.
status: addressed
---
