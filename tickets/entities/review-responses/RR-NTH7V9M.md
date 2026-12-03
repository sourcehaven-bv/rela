---
id: RR-NTH7V9M
type: review-response
title: dataentry imports need the arch-lint allowlist
finding: 'Design: the moved handlers import acl and metamodel, which dataentry may not depend on.'
severity: significant
resolution: 'Addressed: .go-arch-lint.yml lets dataentry depend on acl (permission name) and metamodel (settings page schema listing), with reasons.'
status: addressed
---
