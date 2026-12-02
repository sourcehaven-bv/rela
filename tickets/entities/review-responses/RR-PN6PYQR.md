---
id: RR-PN6PYQR
type: review-response
title: 'Design: collab build id and shell have no seam'
finding: rela-server reads dataentry.EmbeddedBuildID, ShellBoot and httpapi.Headless.
severity: significant
resolution: The UI passed to relaserver supplies build id and shell; headless is the absence of WithUI; Headless global removed in PR 3.
status: addressed
---
