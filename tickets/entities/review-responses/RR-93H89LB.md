---
id: RR-93H89LB
type: review-response
title: Faced rows on a type without declared faces in a unit test
finding: TestResolver_RelatedOnNamedFace uses faces on ticket, which testMeta does not declare.
severity: nit
reason: The resolver never reads declared faces here; the faced characterization and storetest cases cover declared faces.
status: wont-fix
---
