---
id: RR-CRPGIT4
type: review-response
title: An unpadded imported number does not block the padded one
finding: INV/2026/42 and INV/2026/0042 are different strings, so both can exist once a counter runs.
severity: nit
reason: The values are unique as text, which is what the property promises. An import that uses another width is the choice of the operator.
status: wont-fix
---
