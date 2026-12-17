---
id: RR-4MA7LTN
type: review-response
title: Delta-digest lock fails on any host edit
finding: A package step's delta depends on host input, so pinning whole-delta digests contradicts letting editable-only changes pass.
severity: significant
resolution: 'Addressed in the design: the lock pins capability items only; determinism is checked by running each step twice in verify and CI.'
status: addressed
---
