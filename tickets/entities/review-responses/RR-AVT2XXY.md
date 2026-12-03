---
id: RR-AVT2XXY
type: review-response
title: Malformed rows become empty on edit
finding: A non-object row shows as {} and an edit writes it back as {}.
severity: minor
resolution: 'BUG-207Z2M7: RowsWidget checks the stored shape like the server and shows a malformed value read-only with the reason. It never emits for it so a save keeps the value.'
reason: Only a hand-edited file can hold one; the server reports it as a shape error. Follow-up with row keys (TKT-U0M2FS1).
status: addressed
---
