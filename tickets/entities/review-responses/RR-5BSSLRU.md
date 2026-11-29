---
id: RR-5BSSLRU
type: review-response
title: Proxy issuer derives from a non-loopback listen address
finding: With --listen 0.0.0.0 the issuer fails rela's loopback-only JWKS rule with a confusing error.
severity: minor
resolution: A non-loopback --listen is refused with a clear message.
status: addressed
---
