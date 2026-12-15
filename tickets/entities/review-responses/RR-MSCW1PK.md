---
id: RR-MSCW1PK
type: review-response
title: A refused edge of a remote pull is retried
finding: rejectedWrite does not know the refusal, so each pull tries again and records a denied write.
severity: minor
reason: A rejected row is not tried again until its source changes. A policy refusal must heal when the operator changes the policy, as an ACL refusal does. The upgrade note says so.
status: wont-fix
---
