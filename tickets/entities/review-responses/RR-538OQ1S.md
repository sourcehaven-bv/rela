---
id: RR-538OQ1S
type: review-response
title: A cancelled run could be cached
finding: 'Found while fixing the herd: a run under a cancelled request returns an incomplete result that was kept for a minute.'
severity: significant
resolution: A run whose request ended is not kept or shared; TestAnalyzeCache_DoesNotKeepARunWhoseRequestEnded.
status: addressed
---
