---
id: RR-BJ1WWXR
type: review-response
title: The recheck of field gates in the transaction was missing
finding: A flow that starts between the check and the write can lock a field without changing the row version.
severity: significant
resolution: 'Design: WriteRecheck runs per row in the transaction.'
status: addressed
---
