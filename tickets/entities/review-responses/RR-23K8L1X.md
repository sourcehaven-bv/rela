---
id: RR-23K8L1X
type: review-response
title: Tests missed YAML load, gated placement and the editor
finding: 'No YAML load test for analysis: with icon/permission, no handler case for a principal lacking the placed entry''s permission, and no frontend coverage of the analysis kind.'
severity: significant
resolution: Added TestNavAnalysis_ParseFromYAML, a bob (no permission) case in TestSidebarBuiltins_PlacedInNavigation, and navEntryModel.test.ts.
status: addressed
---
