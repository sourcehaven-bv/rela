---
id: RR-4B1FVED
type: review-response
title: A second quick move of the same card is refused
finding: A second drag before the first PATCH returned compared the optimistic edge with the server's old one.
severity: minor
resolution: 'Moves of one card are chained: the next read waits for the previous move.'
status: addressed
---
