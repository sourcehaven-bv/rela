---
id: RR-JHXRYHB
type: review-response
title: Rule looked up three times from two schemas
finding: Engine and checker read the schema separately.
severity: minor
resolution: metamodel.ValidationRuleNamed is the one lookup. The engine resolves the rules from its own meta and passes them to the checker, which no longer reads the schema.
status: addressed
---
