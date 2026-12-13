---
id: RR-OJXI7JC
type: review-response
title: An entity that was never deleted can lose its past
finding: When every face an entity had then was deleted or moved since, its past is hidden from readers who depend on a relation.
severity: significant
resolution: An entity counts as kept when any live row has held the id since before the served row was written, so a kept face is enough. The remaining case fails closed and is documented in DEC-TDEF3GD and the guide.
status: addressed
---
