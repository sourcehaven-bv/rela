---
id: BUG-W439BXH
type: bug
title: Tenant erase tests fail when the background close is slow
description: Two tenant mode tests erase a tenant right after Revalidate. The host closes the tenant in the background, so the schema lock can still be held and the erase is refused.
priority: high
effort: xs
why1: The test erased a tenant while the host was still closing it, so the schema lock was held and the erase was refused.
why2: Revalidate closes a tenant on a separate goroutine. The test took Resident() == 0 as proof that the close had finished, but it only shows that the tenant left the registry.
why3: The close is fast on an idle machine, so the tests passed locally and in most CI runs.
why4: The tests that call Revalidate had no helper for an erase that must wait, although the erase command documents the retry.
why5: Review and the test helpers did not treat a background close as something a test must wait for, so the check on Resident() looked like enough.
prevention: A test that erases a tenant after Revalidate waits until the lock is free through eraseOnceClosed. Resident() is not a signal that a close has finished.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Symptom

`TestTenantMode_CreateServeSuspendErase` failed twice in the CI job "Postgres
Backend (wiring)", on PR 445 and PR 470:

```text
erase failed: tenant: erase org_id "org-b": tenant: locked: open in a running server or being erased
```

## Cause

`Registry.Revalidate` removes a refused tenant from the registry and closes it
on its own goroutine. `Resident()` is then already 0, but the schema lock is
released only when the close finishes. The test erased the tenant at once. When
the close was slow, the erase was refused.

The server works as documented: `rela-server tenant erase` tells the operator to
retry after the close. Only the tests were wrong.

## Reproduction

Add `time.Sleep(3 * time.Second)` before `closeValue` in
`Registry.closeInBackground`, then run:

```bash
RELA_TEST_DATABASE_URL=postgres://... RELA_TEST_DATABASE_REQUIRED=1 \
  go test -race -tags postgres -run 'TestTenantMode_' ./pkg/relaserver/
```

`TestTenantMode_CreateServeSuspendErase` fails at its erase of org-a.
`TestTenantMode_LazyProvisioning` has the same race and fails at its erase of
org-new.

## Fix

The three erases that follow a revalidation retry while the answer is "locked",
for at most 30 seconds. Any other answer is returned at once. The checks that an
erase is refused while a server holds the tenant do not retry.
