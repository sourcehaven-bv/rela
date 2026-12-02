---
id: RR-6J6IALX
type: review-response
title: requeststats lists the reserved underscore names by hand
finding: 'Code review: requeststats.go lists _settings, _palette and _theme by hand although httpapi no longer serves them.'
severity: minor
reason: The list names reserved route words for request statistics, and those routes still exist under the same URLs in a full build. Keeping it independent of which package serves them is intended.
status: wont-fix
---
