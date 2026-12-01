---
id: RR-FHRBYRR
type: review-response
title: 'Design: forgetting WithUI silently makes a caller API-only'
finding: Every NewRouter caller that must serve the UI needs the option; desktop and docscapture were missing from the plan.
severity: significant
resolution: All UI-serving callers (rela-server serve and tenant mode, rela-desktop, docscapture) pass dataentry.RouterOptions. TestRouter_UIOption pins both modes; dataentry tests pin RouterOptions per build tag.
status: addressed
---
