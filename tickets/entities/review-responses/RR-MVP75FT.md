---
id: RR-MVP75FT
type: review-response
title: Copies and conversions gate declared mappings differently
finding: 'A conversion gates only the caller''s values while a copy now gates its whole declared mapping including set: templates.'
severity: nit
reason: 'This is deliberate: the caller chooses a copy''s source and so steers the values a mapping writes, which a conversion''s fixed mapping does not allow. Aligning them would reopen BUG-KABQT1, so the bug''s prevention note records it.'
status: wont-fix
---
