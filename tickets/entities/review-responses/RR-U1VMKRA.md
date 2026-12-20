---
id: RR-U1VMKRA
type: review-response
title: Tests did not compare against GET
finding: The tests compared the create's ETag with the PATCH's, both from the same helper, and the DELETE case passed on the old code.
severity: significant
resolution: TestV1IncomingRelationWrite_JudgesMetaOnSource now compares with handleV1GetRelationTarget over unfaced, faced identity and faced content sources, with 412 cases, on a compiled policy.
status: addressed
---
