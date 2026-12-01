---
id: RR-7F85FYT
type: review-response
title: Scale must be a plain stored number
finding: A roll-up or computed scale would make roll-ups depend on each other and complicate gating.
severity: significant
resolution: Compile rejects scale unless it is a stored integer or decimal property.
status: addressed
---
