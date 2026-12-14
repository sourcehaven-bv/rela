---
id: AM-tenant-audit-separation-in-ci
type: automated-measure
title: The postgres CI job checks that audit records stay in their tenant
description: Runs TestTenantScheduler_WritesOnlyIntoItsTenant. It fails when a scheduler run of one tenant is audited in another tenant's log or is missing from its own.
kind: ci
location: '.github/workflows/ci.yml (Postgres Backend: composition-root wiring tests)'
status: active
---
