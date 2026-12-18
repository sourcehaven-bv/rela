---
id: RR-PJPGIRQ
type: review-response
title: Every missing id costs an extra read in proposal mode
finding: The overlay of created rows read the store although the changeset creates nothing.
severity: minor
resolution: It returns early then.
status: addressed
---
