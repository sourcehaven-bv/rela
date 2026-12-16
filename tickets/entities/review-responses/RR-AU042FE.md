---
id: RR-AU042FE
type: review-response
title: 'Code review: a panic leaves channels detached'
finding: A panic inside the transaction skipped the undo of the channel guards.
severity: minor
resolution: storeAll undoes them in a deferred function. Tested in TestApply_PanicRestoresChannels.
status: addressed
---
