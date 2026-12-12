---
id: RR-RF2E12L
type: review-response
title: related() on faced rows can be refused by a face-restricted grant
finding: Request.GateTraversal refuses an outgoing first hop when the candidate type is readable only on named faces. On the gated validators such a rule is a load error; document and test it.
severity: minor
resolution: Documented in the schema guide; TestAnalyze_RelatedOnFacedType pins the load error for a draft-only reader.
status: addressed
---
