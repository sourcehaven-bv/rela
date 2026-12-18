---
id: RR-5UBV310
type: review-response
title: 'Row references: which row is judged, and what the sync may skip'
finding: The plan did not name the RowRefEdgeGate on ctx, judged adds on the old row, and would drop bypass_acl when writing the edges.
severity: significant
resolution: On a field-gated handle the new check replaces the ctx gate. Adds are judged on the new row and removes on the old one. The sync drops only the field gate. Template and hook references on create are operator output; automation output on update is judged, as on the web.
status: addressed
---
