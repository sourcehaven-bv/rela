---
id: RR-LDTA50Z
type: review-response
title: The end of a scheduled run is underspecified
finding: Cancellation, a panic, a crash, a retry and a run without proposals can leave or duplicate a changeset.
severity: significant
resolution: 'Scripts buffer their changes and store them only on success, under an id derived from the attempt.'
status: addressed
---
