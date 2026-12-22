---
id: RR-LCEU0YB
type: review-response
title: Invalid text in relation meta sent with an entity still answers 500
finding: writeRelationsApplyError did not match the new error.
severity: significant
resolution: It answers 422 with the reason and says that the entity may have been saved. TestWrite_InvalidRelationTextIs422 pins it.
status: addressed
---
