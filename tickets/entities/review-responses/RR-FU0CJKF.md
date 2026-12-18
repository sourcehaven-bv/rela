---
id: RR-FU0CJKF
type: review-response
title: 'Design review: per-page redaction cost'
finding: Up to 400 forWire calls per page.
severity: significant
resolution: No serializer per value; one batch Values query per page, pinned by a test counting value reads.
status: addressed
---
