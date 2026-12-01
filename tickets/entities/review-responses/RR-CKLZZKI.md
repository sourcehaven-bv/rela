---
id: RR-CKLZZKI
type: review-response
title: 'Design: relaserver.Main makes the CLI a Go API'
finding: Flags would become an untracked public contract.
severity: significant
resolution: Policy states flags are the binary's contract; Main forwards them and adds only options.
status: addressed
---
