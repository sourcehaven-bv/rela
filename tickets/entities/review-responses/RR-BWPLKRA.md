---
id: RR-BWPLKRA
type: review-response
title: Global registry blocks the planned table tests
finding: A fake UI and no UI cannot both be registered in one test binary.
severity: minor
resolution: 'Decision 7: a pure function takes the registered UI and is tested directly; RegisterUI panics on a bad name.'
status: addressed
---
