---
id: RR-M8FBAM3
type: review-response
title: 'Security: empty build id disables the collab build check'
finding: 'The relay admits every SPA build when its build id is empty.'
severity: minor
resolution: 'WithCollab with an empty id, or without WithUI, makes Main exit 2; TestNewUIOptions pins it.'
status: addressed
---
