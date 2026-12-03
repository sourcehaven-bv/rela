---
id: RR-1W2NG40
type: review-response
title: 'Design: snapshot mode would be simpler'
finding: Sending the whole body on change removes sent, diff, remove and order.
severity: nit
reason: 'The user chose per-row deltas: a board cell changes one row at a time and a full 100-row page per change costs bandwidth on every client. The diff state is small (keys and hashes).'
status: wont-fix
---
