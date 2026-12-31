---
id: RR-YEFBIQV
type: review-response
title: Guide example is not rewritten by canonicalize_dates
finding: The guide says canonicalize_dates rewrites 2026-01-15T10:00. That form has no seconds, so the step cannot read it and leaves it (issue 615).
severity: minor
resolution: The example is 2026-01-15T10:00:00Z, and the guide says unreadable values stay and are reported in a note.
status: addressed
---
