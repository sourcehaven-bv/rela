---
id: RR-K8XM0D7
type: review-response
title: 'Code review: the production wiring of the transaction view has no test'
finding: The apply tests built their own ACL graph. Nothing proved that the wired ACL and related() conditions read the open transaction.
severity: significant
resolution: internal/appbuild/changesetapply_test.go builds the real services and runs on fsstore, sqlite and postgres.
status: addressed
---
