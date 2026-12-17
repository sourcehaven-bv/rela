---
id: RR-K40P0LA
type: review-response
title: 'Code: served-class test passes on an empty slice'
finding: The loop over groups checks nothing if Groups comes back empty.
severity: minor
resolution: Added a length check with t.Fatalf before the loop.
status: addressed
---
