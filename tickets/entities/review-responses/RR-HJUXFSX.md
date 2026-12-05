---
id: RR-HJUXFSX
type: review-response
title: Group key text can collide
finding: groupKeyText separated values with NUL, so values containing NUL could collide across two-key groups.
severity: minor
resolution: Length-prefixed values; TestGroupKeyText_DoesNotCollide.
status: addressed
---
