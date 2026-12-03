---
id: RR-XXIMOGB
type: review-response
title: Names in drafted flow mappings unquoted
finding: 'Automated security review: a name with a comma, brace or colon (no control character) could change a drafted step''s structure in a flow mapping.'
severity: minor
resolution: 'generate.go writes every name in a step through flowYAML: plain identifiers as is, anything else JSON double-quoted. TestGenerate_QuotesNamesInSteps.'
status: addressed
---
