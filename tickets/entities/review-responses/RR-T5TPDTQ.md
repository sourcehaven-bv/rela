---
id: RR-T5TPDTQ
type: review-response
title: One live edit discards a whole scheduled run
finding: An ordinary edit of one row during the run drops all its proposals and repeats its AI calls.
severity: significant
resolution: 'The changes are planned again on the current values and stored again, at most three times. The run still ends when a row is gone, a check now fails or a generated id was taken.'
status: addressed
---
