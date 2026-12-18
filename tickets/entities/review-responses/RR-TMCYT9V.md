---
id: RR-TMCYT9V
type: review-response
title: 'A relation param still guesses its direction'
finding: 'The read falls back to the side of the first type when the direction is empty.'
severity: significant
resolution: 'A relation param without a direction is an error on the read; load settles it.'
status: addressed
---
