---
id: RR-G8HVJKI
type: review-response
title: 'Parse imports without build tags'
finding: 'go list misses tag and GOOS variants.'
severity: significant
resolution: 'Test 1 parses every .go file with parser.ImportsOnly.'
status: addressed
---
