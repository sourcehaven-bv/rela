---
id: RR-CPUOPQN
type: review-response
title: 'Code: uiconfig still imports dataentryconfig'
finding: 'quickentry.go and about.go used internal/dataentryconfig.'
severity: significant
resolution: 'Switched both to uiconf; go list shows only pkg imports.'
status: addressed
---
