---
id: RR-PN925D7
type: review-response
title: 'Design: disable_custom_injection is a security flag'
finding: Moving it behind UI parsing lets a missing or failed parse re-enable custom JS.
severity: significant
resolution: Kept app.disable_custom_injection in dataentryconfig.
status: addressed
---
