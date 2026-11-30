---
id: RR-AVT2XXY
type: review-response
title: Malformed rows become empty on edit
finding: A non-object row shows as {} and an edit writes it back as {}.
severity: minor
reason: Only a hand-edited file can hold one; the server reports it as a shape error. Follow-up with row keys (TKT-U0M2FS1).
status: deferred
---
