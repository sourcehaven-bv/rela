---
id: RR-DDXLGDM
type: review-response
title: Command-render cache file not keyed by document
finding: The cache file name held the entry and content hash only, so two command documents over one entry could answer with each other's render (pre-existing; the Markdown now rides on it).
severity: significant
resolution: documentCacheFile includes a hash of the document id; TestHandleV1Documents_CacheIsPerDocument fails without it.
status: addressed
---
