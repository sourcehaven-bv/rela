---
id: RR-LEB7YI7
type: review-response
title: Classification audit drops a type when conferred roles add faces
finding: classification_acl.go skipped every type whose ReadQuery was not AllowAll. With the fix a face-scoped global role next to a conferring relation gets a Query so the audit reported it reads nothing of the type.
severity: significant
resolution: Added ReadQueryResult.ReadsEveryRow(face). The audit asks it over the type's faces. TestClassificationViewFor_FaceScopedGlobalWithConferredRole fails on the old check.
status: addressed
---
