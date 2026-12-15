---
id: RR-5JV7MDT
type: review-response
title: 'The Link header is written twice'
finding: 'The handler writes the links for the real total and then again for the reachable total.'
severity: nit
resolution: 'setListHeaders takes both totals in one call.'
status: addressed
---
