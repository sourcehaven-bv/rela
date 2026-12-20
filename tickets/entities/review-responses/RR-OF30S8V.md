---
id: RR-OF30S8V
type: review-response
title: Scale required even when the roll-up declares one
finding: compileAvg refused a decimal related property without scale even when the roll-up declares its own scale.
severity: minor
resolution: The related scale is required only when the roll-up has none; TestCompile_Avg avg_loose pins it.
status: addressed
---
