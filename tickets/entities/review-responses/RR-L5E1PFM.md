---
id: RR-L5E1PFM
type: review-response
title: Markdown passes through no sanitizer
finding: The Markdown response is raw renderer output.
severity: significant
resolution: Neither form is sanitized on the server (the HTML is rendered with goldmark WithUnsafe); DocumentResponse docs and the API reference now say a client sanitizes what it renders.
status: addressed
---
