---
id: RR-9ARPXQ6
type: review-response
title: Query config that cannot work passed validation
finding: An alias as entity_type, an ambiguous or unrelated anchor, sorting by created_at and an unknown sort direction were accepted.
severity: significant
resolution: 'Config validation refuses each of them. Test: TestValidateQueriesRefusesUnworkable.'
status: addressed
---
