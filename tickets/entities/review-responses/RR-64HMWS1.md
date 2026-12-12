---
id: RR-64HMWS1
type: review-response
title: Configure and rela validate skip the person-type check
finding: CheckTriggerData did not pass WithPersonType, so a config could pass Configure and fail at load.
severity: significant
resolution: CheckTriggers/CheckTriggerData take the acl policy and pass WithPersonType; Configure, flow validate and rela validate use it.
status: addressed
---
