---
id: RR-L61JC3D
type: review-response
title: MCP hides load and script errors
finding: 'handleAnalyzeValidations skips LoadErrors so a per: entity rule with no picker or a refused related() reads as a pass. PR 361 (BUG-7I1NIQ3) adds the errors list; this fix must build on it.'
severity: significant
resolution: Built on PR 361 (merged into this branch); MCP and JSON list rules that did not run.
status: addressed
---
