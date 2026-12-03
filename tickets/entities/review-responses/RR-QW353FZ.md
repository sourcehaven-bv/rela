---
id: RR-QW353FZ
type: review-response
title: Edge mark is not bound to a principal
finding: The mark holds only a time, so linked code could pair it with another principal on a round context.
severity: nit
reason: UI code is trusted linked code (DEC-QN21QLD); the key is unexported and a bound Request rejects a mismatched principal.
status: wont-fix
---
