---
id: RR-N1EY6XZ
type: review-response
title: The channel output pre-check does not ask the relation rule
finding: managerOutputs.Check asks only the ACL for a create's relation, so a post can pass and its output fail.
severity: significant
resolution: Documented on CheckRelate. The pre-check has no property values to evaluate a `when:` with, and it does not ask the field gate for creates either. The write refuses with the forbidden code.
status: addressed
---
