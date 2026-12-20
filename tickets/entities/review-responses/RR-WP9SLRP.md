---
id: RR-WP9SLRP
type: review-response
title: Faced identity-scoped source judged on a missing row
finding: For an identity-scoped edge from a faced source the incoming view read the zero-face row, which does not exist, so meta came back empty and every If-Match from a GET answered 412.
severity: significant
resolution: relationSourceRow resolves the source as GET does (world face, then first readable face) and every route judges with relationView on that row; the faced identity case is in the new table test.
status: addressed
---
