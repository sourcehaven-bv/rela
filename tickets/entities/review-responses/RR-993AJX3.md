---
id: RR-993AJX3
type: review-response
title: A delete without a face removes faces the reviewer cannot see
finding: A bare id on a type with faces deletes the whole entity after a read check on one face.
severity: significant
resolution: 'Design: Plan and Apply refuse such a delete. One op deletes one face.'
status: addressed
---
