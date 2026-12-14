---
id: RR-EK3LIJR
type: review-response
title: --prose loses the report on an unreadable file
finding: collectProse returned a plain list error, so analyze all --prose wrote no JSON and exited 1.
severity: significant
resolution: collectProse returns an IncompleteScanError with the partial report; TestAnalyzeAll_ProseKeepsReport.
status: addressed
---
