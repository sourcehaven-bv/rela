---
id: RR-PM88MSI
type: review-response
title: acl.yaml grants widen silently when a relation gains a type
finding: 'An untyped related() in an acl.yaml when: would load and widen a grant as soon as a type is added to the relation''s to: list with no load error.'
severity: significant
resolution: 'affordances.PolicyResolver.compile refuses an untyped union in every acl.yaml when: with an error asking for type=. TestNew_GrantWhenRefusesUntypedUnion covers visible: and fields:.'
status: addressed
---
