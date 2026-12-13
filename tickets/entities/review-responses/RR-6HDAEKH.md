---
id: RR-6HDAEKH
type: review-response
title: 'Code review: versions hold a state that was never committed'
finding: Versions were recorded from the prepared rows, without the values that relation triggers wrote after that. A row that only a trigger changed got no version.
severity: significant
resolution: Every written row is read at the end of the transaction, and its version is recorded from that. Tested in TestApply_VersionsFinalState.
status: addressed
---
