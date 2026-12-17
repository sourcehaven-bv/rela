---
id: RR-XVQHWNK
type: review-response
title: Deleted history still leaves content elsewhere
finding: Audit Before/After keep content for audit.keep; history-purge also clears remote copies and pending on.deleted job state; proposals.PurgeEntity exists.
severity: significant
resolution: The job does the same cleanup as history-purge; docs and report state that effective content retention is the longest of history.deleted and audit.keep.
status: addressed
---
