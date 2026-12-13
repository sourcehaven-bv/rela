---
id: RR-KY7D8YS
type: review-response
title: 'Security review: a relation in the selection grants the right for its own trigger'
finding: A trigger of a relation on a created row was authorized after the relation was written. A relation that confers a role through inheritance then gave the reviewer the right that the trigger write needs.
severity: significant
resolution: The right to write each created row is decided before the relations are written (judgeTriggers). Stored rows are judged on the state from before the transaction. A refusal writes one denied-write record. Tested through the production wiring on three backends in internal/appbuild/changesetapply_test.go.
status: addressed
---
