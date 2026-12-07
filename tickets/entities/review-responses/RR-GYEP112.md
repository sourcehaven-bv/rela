---
id: RR-GYEP112
type: review-response
title: Retag after a row conflict loses the edit
finding: Write and Push can carry a rows field while a row of it is in conflict; moving the tag then makes the conflicted row look unchanged.
severity: significant
resolution: Retag is already false when conflicts exist; the guide now says not to move the tag while conflicts is not empty.
status: addressed
---
