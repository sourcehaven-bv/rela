---
id: RR-6IQ8VO7
type: review-response
title: Legacy name still grants through the graph
finding: Only assignments moved; a user entity with principal webhook:<event> still resolves for a request asserting it.
severity: significant
resolution: IsReserved now covers webhook:, so a request naming it is refused at the edge whatever the graph says.
status: addressed
---
