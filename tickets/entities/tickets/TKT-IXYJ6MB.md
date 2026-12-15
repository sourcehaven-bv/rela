---
id: TKT-IXYJ6MB
type: ticket
title: Run the remaining backend-agnostic tests on postgres
kind: test
priority: medium
effort: m
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

Test files that exclude the postgres build never run on the backend for
networked use. The CI guard from BUG-TDQ7T2D does not see them, because it only
checks tests that the postgres build compiles. This follows TKT-4WP8O8J.

Each file falls into one of three groups:

1. It tests the default (fs) build itself, or has a postgres counterpart. It
stays as it is.
2. It was excluded only because its setup passed no database URL. It now uses
`backendtest` and runs on every build.
3. It was excluded because it wrote entities as markdown files, which the
postgres and sqlite builds do not read. It now seeds through the store and runs
on every build.

## Files

Group 3, now seeded through the store and run on every build:

- `internal/appbuild/appbuild_states_warn_test.go`: a first build stores the
state rows, and the warning is read from the second build over the same backend.
It still excludes memorybackend, where each build starts with an empty store.
- `internal/appbuild/ceilingonly_test.go`
- `internal/appbuild/fieldredaction_test.go`
- `internal/appbuild/gatedreads_traversal_test.go`
- `internal/appbuild/idproles_erase_test.go`
- `internal/appbuild/leases_test.go`
- `internal/appbuild/notify_test.go`
- `internal/appbuild/notify_watchers_test.go`
- `internal/appbuild/piles_owner_test.go`
- `internal/appbuild/piles_wiring_test.go`
- `pkg/relaserver/rowgrants_test.go`: also group 2. The server now starts
without config editing, which the row grants do not use and which the postgres
build refuses.

Group 2, now run on every build:

- `internal/appbuild/realtime_runas_agree_internal_test.go`,
`realtime_runas_internal_test.go`, `realtime_runas_test.go`,
`realtime_timerwake_internal_test.go`, `realtime_test.go`,
`realtime_service_test.go`: they assemble over an in-memory store, which needs
no database URL. Nothing but the tag kept them off postgres. Four of their tests
move to `realtime_localchannels_test.go` (group 1).
- `pkg/relaserver/ui_test.go`, `pkg/relaserver/affordance_profile_test.go`:
discovery now gets the backend from `backendtest.Options`.
- `pkg/relaserver/server_helpers_test.go` (new): the server helpers these
files share with the Configure tests. `configure_helpers_test.go` keeps its tag.

Group 1, left as they are:

- `internal/appbuild/realtime_localchannels_test.go` (new): four tests that
expect a channel store to outlive an in-memory store between two assemblies.
That holds where channels live in the project directory. On postgres they live
in a pgstore's database.
- `internal/appbuild/backfill_fs_internal_test.go`,
`searchindex_watermark_internal_test.go`: the persistent bleve index, which the
postgres build does not have.
- `internal/appbuild/channelhints_fs_test.go`: the file journal of channel
hints.
- `internal/appbuild/flowedits_race_sqlite_test.go`: the write mutex of the
sqlite store.
- `internal/appbuild/openassemble_local_test.go`,
`piles_nopostgres_test.go`, `syncbackend_fs_test.go`,
`versionsweep_nosweep_test.go`: the non-postgres side of a behavior with a
postgres counterpart.
- `internal/cli/lease_fs_test.go`: writes the lease file of the fs build.
- `internal/cli/mcp_wiring_fs_test.go`: the directory layout of the fs store.
`mcp_wiring_sqlite_test.go` is the sqlite counterpart.
- `internal/httpapi/live_inbox_bench_fs_test.go`: counterpart of
`live_inbox_bench_postgres_test.go`.
- `pkg/relaserver/configure_test.go`, `configure_flows_test.go`,
`configure_mcp_test.go`, `configure_screens_test.go`: Configure on the fs build.
The postgres build refuses config editing
(`TestConfigEditing_RefusedOnPostgres`), and sqlite has
`configure_shared_test.go`.
- `pkg/relaserver/tenantcmd_other_test.go`: the refusal of tenant commands
without postgres.
- `pkg/relaserver/watcher_gitcrypt_test.go`: how fsstore reads a locked
git-crypt file.

- `internal/dataentrywire/relation_rules_test.go` (group 2): its setup now
  passes `backendtest.DSN`. It reads denied writes through
  `backendtest.AuditRecords`, because the database builds keep the audit log
  in the database rather than in the memory sink.

No test failed on postgres because of a difference in behavior.

## Acceptance criteria

1. Every file that excludes postgres is listed with its group.
2. The converted tests pass on the default, sqlite and postgres builds.
3. No assertion is weakened. A real difference in behavior on postgres is
filed as a bug, not worked around.
