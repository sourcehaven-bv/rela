---
id: RR-Z1VC4DR
type: review-response
title: 'A served relation default breaks the current web form'
finding: 'The web form reads `default` of a relation field and uses it as an id. `$user` would become a literal id, and a hidden id would stop the create.'
severity: significant
resolution: 'The API sends only `has_default: true`. The value comes from `/_assign?form=`. `TestRelationDefault_WireHidesTheValue` pins it.'
status: addressed
---
