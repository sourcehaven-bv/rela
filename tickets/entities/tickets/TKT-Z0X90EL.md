---
id: TKT-Z0X90EL
type: ticket
title: ACL and affordance 403s as problem+json
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

ACL and affordance 403 responses use the old `{error, rule_kind, rule_id,
reason}` body while every other error is an RFC 9457 problem document. Answer
them as `application/problem+json` of type `forbidden`: `detail` carries the
reason, and `rule_kind` and `rule_id` stay as extension members naming the
config-declared rule. An entity id the caller may not read keeps the uniform
404. The SPA reads the new shape through its problem-document path.
