---
id: RR-BUJAJN0
type: review-response
title: Editor bundle outlived a router built without a UI
finding: NewRouter stored the bundle on App only when a UI was given, so a later API-only router served the earlier UI's bundle.
severity: significant
resolution: NewRouter now stores an empty bundle first; the apps tests build their router with a stub UI.
status: addressed
---
