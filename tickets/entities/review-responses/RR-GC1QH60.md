---
id: RR-GC1QH60
type: review-response
title: Failed row load locks the grid
finding: loadRows never cleared error after a later success.
severity: significant
resolution: A successful load clears the error; test added.
status: addressed
---
