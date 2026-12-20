---
id: BUG-4TCOET4
type: bug
title: A request can still act as the legacy IdP webhook name
description: A caller can be mistaken for an IdP in historical audit attribution.
priority: low
why1: The request gate accepts the legacy webhook prefix.
why2: The reservation check only covered current identities.
why3: The migration moved grants but retained a separate legacy audit classifier.
why4: The two identity checks used different namespace lists.
why5: The request boundary lacked a regression case for retired system names.
prevention: Use one reservation check for request rejection and historical classification.
started: "2026-12-20"
completed: "2026-12-20"
status: done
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
