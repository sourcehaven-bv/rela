---
id: RR-ESWWQUY
type: review-response
title: 'Design: keychain, tokens and host settings undefined'
finding: Their natural signatures leak tokenstore, secrets, ai and mail types.
severity: critical
resolution: Keychain is a consumer-side blob interface; Settings lives on LocalProject with DTOs and never returns secret values.
status: addressed
---
