---
id: RR-30KZ37O
type: review-response
title: 'Design: textanchor is fuzzy'
finding: The comments resolver folds whitespace and accepts 0.80 matches; wrong for writes.
severity: significant
resolution: Dropped textanchor. Hunks relocate only on an exact, unique byte match with exact context; insertions by exact context.
status: addressed
---
