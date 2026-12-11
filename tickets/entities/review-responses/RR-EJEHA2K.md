---
id: RR-EJEHA2K
type: review-response
title: standUp duplicates rela-server wiring
finding: internal/docssite standUp builds httpapi.NewApp with its own option list, which can drift from pkg/relaserver.
severity: minor
reason: Pre-existing duplication moved unchanged; sharing it with pkg/relaserver is a separate refactor and not needed for the extraction.
status: deferred
---
