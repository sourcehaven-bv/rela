---
id: RR-36XPOG4
type: review-response
title: CalDAV body round trip changes line endings
finding: DESCRIPTION round trips turn LF into CRLF and drop trailing newlines, so an unchanged body looked changed.
severity: significant
resolution: sameCalDAVBody compares after normalising line endings and trailing newlines.
status: addressed
---
