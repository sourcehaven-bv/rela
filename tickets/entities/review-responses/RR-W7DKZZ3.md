---
id: RR-W7DKZZ3
type: review-response
title: 'One bad default drops all defaults of the form'
finding: 'The list assign code answers 404 on the first id it cannot read, turns a read error into 404, and does not check the type of the entity.'
severity: significant
resolution: '`formDefaults` leaves out a default that cannot be used and keeps the others. A failed read of a fixed id is a 500. The type is checked against the relation and the field''s `target_type`.'
status: addressed
---
