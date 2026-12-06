---
id: RR-KVTELWA
type: review-response
title: Re-read could throw and leave status saving
finding: assertTarget inside the awaited re-read in catch could throw and skip setStatus/onError.
severity: minor
resolution: 'The re-read no longer throws: a failed or mismatched read returns an empty set.'
status: addressed
---
