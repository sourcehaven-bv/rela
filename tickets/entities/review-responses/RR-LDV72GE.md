---
id: RR-LDV72GE
type: review-response
title: 'Design: copy onto an existing face overwrites the body'
finding: 'buildCopyTarget sets target.Content from the source on a fields: all copy without consulting the field gate.'
severity: significant
resolution: 'Only a same-entity fields: all copy (promote/adopt) replaces the body. It is an operator-declared step guarded by the copy''s own guard and the update grant, and it is the intended way to change adopted text. Documented in GUIDE-acl-overview.'
reason: 'Won''t fix: only a same-entity fields: all copy (promote or adopt) replaces the body. That copy is an operator-declared step, guarded by the copy''s own guard and the update grant, and it is the intended way to change adopted text. The security guide lists copies as uncovered and advises guarding them.'
status: wont-fix
---
