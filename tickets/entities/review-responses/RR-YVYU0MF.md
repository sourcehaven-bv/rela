---
id: RR-YVYU0MF
type: review-response
title: UIHost was turning into a service locator
finding: 'Design: handing the UI the App''s logo/palette/settings services widens the seam to every method they expose.'
severity: significant
resolution: 'Addressed: UIHost carries func-field bundles AppearanceReads and AppearanceWrites plus Routes; dataentry sees no httpapi service type.'
status: addressed
---
