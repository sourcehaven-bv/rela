---
id: RR-OK9YUYI
type: review-response
title: "Mermaid version hard-coded in the loader and no load error handling"
finding: "Upgrading the vendored file would 404 every diagram; a failed load left raw text."
severity: nit
resolution: "The file is mermaid.min.js with a VENDORED note; onerror restores the code blocks."
status: addressed
---
