---
id: RR-FA656Y3
type: review-response
title: 'No use-after-close on drain timeout'
finding: 'Close closed services after the drain timed out.'
severity: significant
resolution: 'Close returns ErrDrainTimeout and leaves services open; WriteSetup uses the same policy; tests added.'
status: addressed
---
