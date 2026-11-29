---
id: RR-3YB423L
type: review-response
title: Ad-hoc filters string-compare rows values
finding: filter/match.go and sort.go fall back to string compare; CLI/MCP/API filters are not covered by config-load checks.
severity: significant
resolution: 'Plan: filter and sort compilation refuse a rows property for every entry point.'
status: addressed
---
