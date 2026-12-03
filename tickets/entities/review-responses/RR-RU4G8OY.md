---
id: RR-RU4G8OY
type: review-response
title: Pre-move read ignores the board's world
finding: On a world-scoped board the GET read default-world edges, so a card whose target is missing from the world was always refused.
severity: minor
resolution: The GET passes the board's world parameter.
status: addressed
---
