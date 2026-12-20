---
id: BUG-S6S1Z0
type: bug
title: IdP webhook principal is outside the reserved prefix
description: IdP webhook actions run as webhook:<event> which is outside the reserved prefix. A request can therefore assume that principal.
priority: high
effort: s
why1: The IdP webhook stamped its action principal as webhook:<event>, which IsReserved does not cover, so the request boundary let a caller assert it.
why2: The webhook receiver was added after the reserved-prefix rule and picked its own namespace, documented as not reserved but naming no person.
why3: Nothing checks that names rela stamps for non-human callers fall under a reserved prefix; the rule lived only in the IsReserved godoc.
why4: Reserved names are a convention per entry point rather than a property tested across all stamped identities.
why5: There was no single list of stamped identities to test against.
prevention: TestRelaIdentitiesAreReserved loops over the registry IsRelaIdentity reads and requires every identity to be reserved, so registering a new identity covers it.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

IdP webhook actions run as `webhook:<event>`
(internal/dataentry/webhook.go:180). That name is not under `system:` or
`integration:`, so `principal.IsReserved` does not refuse it at the request
boundary. A request that asserts it through `-principal-header` inherits
whatever grants an operator gave that principal in acl.yaml.

## Fix

Use a name under the reserved prefix (for example `system:webhook:idp:<event>`)
and keep accepting the old name in acl.yaml with a load warning.

Found during TKT-NXRFDU.
