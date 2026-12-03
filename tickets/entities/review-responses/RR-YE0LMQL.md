---
id: RR-YE0LMQL
type: review-response
title: 'Design: replace ignores mode change'
finding: Same key and path with a different mode keeps the old sub.
severity: significant
resolution: replace compares mode, so a mode change makes a new subscription that starts with a reset. A kept subscription keeps its sent rows and is not reset (code review); a client that lost its rows uses a new key.
status: addressed
---
