---
id: RR-U3LIUBG
type: review-response
title: 'Design: Setting the counter last is fragile and a lost race gives a 422'
finding: A hook that creates a second entity would read the old counter, and an import can take the number between the check and the write.
severity: minor
resolution: The plan advances the counter directly after CreateEntity, never lowers it, and retries a conflict on the sequence property.
status: addressed
---
