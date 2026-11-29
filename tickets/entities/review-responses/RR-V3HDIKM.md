---
id: RR-V3HDIKM
type: review-response
title: "Proxy allows ::1 but builds a broken issuer"
finding: "An IPv6 listen address produced an invalid issuer URL."
severity: minor
resolution: "::1 is no longer accepted; only 127.0.0.1 and localhost."
status: addressed
---
