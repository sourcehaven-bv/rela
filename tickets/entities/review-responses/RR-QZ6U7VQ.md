---
id: RR-QZ6U7VQ
type: review-response
title: 'Code: PermSettingsEdit string copy'
finding: 'uihost copied the permission string.'
severity: nit
resolution: 'pkg/uihost declares its own string "settings:edit"; TestUIHost_PermSettingsEditMatchesACL pins it equal to acl.PermSettingsEdit.'
status: addressed
---
