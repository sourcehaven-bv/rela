---
id: BUG-4TCOET4
type: bug
title: A request can still act as the legacy IdP webhook name
description: The legacy webhook:<event> prefix is not reserved, so a request may claim it and have its writes labelled as the identity provider in the audit view.
priority: low
status: backlog
severity: low
---

## Description

#604 moved the IdP webhook to `system:webhook:idp:<event>` and moves legacy `webhook:<event>` assignments in `acl.yaml` to the new name. The legacy prefix is not reserved: `principal.IsReserved` does not match it, so a header, environment or JWT identity can still claim `webhook:<event>`.

The claim borrows no assignment any more, but `visibility.SystemActor` treats
the legacy prefix as a system actor. Writes by such a request are therefore
labelled as the identity provider in the audit view and are never resolved to a
user entity, which lets a caller disguise its own writes.

## Fix direction

Reserve `principal.LegacyIDPWebhookPrefix` in `IsReserved`, so the request edge
refuses it, and keep reading old audit records with it as before. Pin it in
`reserved_principal_test.go`.
