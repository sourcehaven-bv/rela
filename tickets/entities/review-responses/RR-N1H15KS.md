---
id: RR-N1H15KS
type: review-response
title: 'Code: headless lint skips the headless main'
finding: 'cmd/rela-server/ui_headless.go was only reached by the forbid check.'
severity: nit
resolution: 'The headless golangci-lint target includes ./cmd/rela-server/...'
status: addressed
---
