---
id: RR-99EIRTV
type: review-response
title: Hand-built policies skip the move
finding: NewDeclarative does not call Validate.
severity: minor
reason: 'The legacy name is now refused at the request edge so a hand-built policy''s webhook: key grants nothing to a request; such policies are tests and wiring that build the reserved name directly.'
status: wont-fix
---
