---
id: BUG-S6S1Z0
type: bug
title: IdP webhook principal is outside the reserved prefix
description: IdP webhook actions run as webhook:<event> which is outside the reserved prefix. A request can therefore assume that principal.
priority: high
effort: s
why1: A request can name an IdP webhook principal.
why2: The receiver uses the unreserved webhook prefix.
why3: The request boundary reserves system and integration names.
why4: The IdP convention predates the shared webhook namespace.
why5: Tests treated the old name as a regular user.
prevention: Use reserved IdP identities and migrate legacy policy assignments on load. Verify the legacy name loses its assignment.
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
## Deployment and review

The reserved identity also selects the webhook baseline. If IdP sync needs to
update a user, grant that operation to the event identity and allow it in the
baseline. The [ACL guide](../../../docs/acl-overview.md#selecting-a-baseline)
shows the assignment migration. The Go documentation and
TestPrincipalType_DerivedFromWebhookName cover IdP events alongside declarative
hooks (review of #604, issues #619 and #620).
