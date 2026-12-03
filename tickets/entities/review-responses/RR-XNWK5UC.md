---
id: RR-XNWK5UC
type: review-response
title: 'Code: go on PATH may differ from test toolchain'
finding: Export data from another go version fails to import.
severity: significant
resolution: Runs go from PATH with GOFLAGS cleared and fails if go env GOVERSION differs from runtime.Version().
status: addressed
---
