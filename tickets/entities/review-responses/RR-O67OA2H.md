---
id: RR-O67OA2H
type: review-response
title: Appearance writes must enforce settings:edit themselves
finding: 'Security design review: the handler pre-check alone leaves the capability usable by any future caller without the check.'
severity: minor
resolution: 'Addressed: every AppearanceWrites save runs permitsSettingsEdit and returns ErrSettingsEditForbidden. TestAppearanceWrites_Gate covers all ACL modes.'
status: addressed
---
