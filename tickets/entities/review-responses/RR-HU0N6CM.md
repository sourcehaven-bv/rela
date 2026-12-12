---
id: RR-HU0N6CM
type: review-response
title: Abstract user_entity_type gives false load errors
finding: Person-type checks compared against the abstract name, not its variants.
severity: minor
resolution: canBePerson expands both sides; TestEngine_NotifyAbstractPersonType.
status: addressed
---
