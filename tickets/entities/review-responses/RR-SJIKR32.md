---
id: RR-SJIKR32
type: review-response
title: Webhook route lies outside the API middleware
finding: POST /hooks/{id} binds its own identity after the middleware ran.
severity: significant
resolution: 'The hook handler checks the mode after its bind. Test: TestWriteMode_WebhookRefuses.'
status: addressed
---
