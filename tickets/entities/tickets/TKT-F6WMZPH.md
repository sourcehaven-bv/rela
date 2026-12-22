---
id: TKT-F6WMZPH
type: ticket
title: Test the ACL checks that mutation testing found unguarded
kind: test
priority: medium
effort: xs
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

## Problem

A mutation-testing run (gremlins v0.10.0) on `internal/acl` applied 939 small
changes to the code. 162 of them passed every test in the package. Four of those
would widen access, and also passed the tests of 14 dependent packages:

- `filterPermissions`: a client permission allowlist would add permissions the
role does not hold.
- `RowGrant.coversFace`: a bare conditional write entry would cover named faces.
- `RowRoles.at`: an entry on one type would count on another type that has the
same condition, or on a face it does not name.
- `RowRoles.onFamily`: a read, update or delete entry would also grant rename.

The code is correct today. Only the tests are missing.

## Approach

Add table tests in `internal/acl` that go through `Request.AuthorizeWrite` for
the row grants and through `compiledCeiling.clamp` for the permission list. No
production code changes.

## Verification

Apply each mutant on its own with `go test -overlay` and confirm that a new test
fails. Without a mutant the package passes.
