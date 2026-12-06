---
id: RR-U9D3YPN
type: review-response
title: Empty Lua table rejected as rows
finding: Lua turns {} into an empty object. canonicalRows rejected it so a connector reporting no rows crashed.
severity: significant
resolution: canonicalRows and the merge read values through metamodel.RowsOf. An empty rows value counts as empty in Equal and Digest. A Lua test clears with lines = {}.
status: addressed
---
