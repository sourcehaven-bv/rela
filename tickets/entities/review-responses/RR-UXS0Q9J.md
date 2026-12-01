---
id: RR-UXS0Q9J
type: review-response
title: Logo save responses read the URL after the store lock is released
finding: 'Code review: PUT logo and theme import returned LogoURL() read after SaveLogo; a concurrent delete or upload could report another logo.'
severity: significant
resolution: 'Addressed: AppearanceWrites.SaveLogo returns the URL computed from the saved bytes.'
status: addressed
---
