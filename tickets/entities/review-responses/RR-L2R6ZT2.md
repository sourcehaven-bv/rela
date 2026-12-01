---
id: RR-L2R6ZT2
type: review-response
title: 'GitHub token sent only to github.com'
finding: 'Clone sent the keychain token to any HTTPS host and copied it to .git/credentials.'
severity: critical
resolution: 'Token sent only to github.com; storeCredentials not called; test with a foreign TLS host.'
status: addressed
---
