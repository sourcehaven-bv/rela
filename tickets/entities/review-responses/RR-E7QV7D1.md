---
id: RR-E7QV7D1
type: review-response
title: Labels of download tokens had no limit
finding: '[security] The number of tokens was limited, but each one kept a label of up to 64 KiB for 30 minutes.'
severity: significant
resolution: mintFileToken cuts the label to 4 KiB before it is stored or sent.
status: addressed
---
