---
id: RR-88TYJAJ
type: review-response
title: Background scripts lack the acl.yaml identity caveat
finding: The mail and HTTP recipes run as system:automation; with an acl.yaml that identity needs a role or the job cannot read the entity.
severity: significant
resolution: Added a paragraph under the event table on the background identity and the role it needs.
status: addressed
---

The mail and HTTP recipes run as system:automation; with an acl.yaml that
identity needs a role.
