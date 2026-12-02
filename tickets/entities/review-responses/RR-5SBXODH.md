---
id: RR-5SBXODH
type: review-response
title: 'Code: binaries rely on blank imports'
finding: Fail-closed validation depends on each binary linking uiconfig; nothing guards it.
severity: significant
resolution: Added TestBinariesLinkUIConfigChecks (archguard) over every cmd for the default and headless tags.
status: addressed
---
