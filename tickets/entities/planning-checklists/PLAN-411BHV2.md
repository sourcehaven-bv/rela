---
id: PLAN-411BHV2
type: planning-checklist
title: 'Planning: Retention periods: retention.yaml, audit retention job and a report'
started: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: `retention.yaml` with `audit.keep`, the 1095-day floor with an env
opt-out, the 7-day delay for shorter periods, shared job scheduling (hourly
tick, boot enqueue, last-run marker, scheduled next run), audit retention on
pg, sqlite and fs, `rela retention report`, and the guide.
Out: history retention (TKT-5OEBSQS), legal hold, rewriting audit records,
retention per classification class, making operational timers configurable.

**Acceptance Criteria:**
1. `retention.yaml` loads, validates and hot-reloads; a runtime break keeps the
   last good config. Test: config package table tests and a reload test.
2. `audit.keep` below 1095d fails without `RELA_RETENTION_ALLOW_SHORT_AUDIT=1`.
   Test: validation table test with and without the env.
3. A shorter period applies after 7 days, a longer one at once. Test: fake
   clock over the `state.KV` pending marker.
4. Audit retention prunes in capped calls on pg and sqlite and `rela audit
   verify` passes after. Test: sqlaudit conformance harness, new case.
5. fs deletes only old `YYYY-MM-DD.jsonl` files in the audit dir. Test: temp
   dir with old, young, odd-named and symlinked entries.
6. The job runs after restart and per tenant, including an evicted tenant.
   Test: jobs test for the last-run marker; tenant-mode integration test where
   the sweep opens an evicted tenant with the scheduled next run.
7. `rela retention report` lists every store, with dry-run counts. Test: CLI
   golden test.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the options were discussed with the user and recorded in the ticket)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: retention over rela's own stores; River already cleans finished jobs)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the design reuses rela's own patterns)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- Record retention job: `internal/appbuild/records_retention.go`.
- Soft-delete GC job: `internal/appbuild/softdeletegc.go`.
- Audit prune with chain anchor: `internal/audit/sqlaudit/prune.go`, CLI
  `internal/cli/audit.go`.
- Period parser: `metamodel.ParseRetention` (`internal/metamodel/records.go`).
- Tenant sweep that opens evicted tenants with due River jobs:
  `internal/tenant/sweep.go`, `internal/tenant/sweep_postgres.go`.
- Config files through `config.Loader` (`internal/config`) and
  `configRootFiles` (`internal/appbuild/projectfiles_sqlite.go`).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
See the ticket's Design section. Alternatives rejected: a block in `app.yaml`
(policy mixed with UI settings), per-subsystem settings only (no overview, no
audit job), retention driven by `classification.yaml` (breaks
`.agents/rules/classification.md`), a Lua schedule for audit prune (needs a
delete-capable Lua binding and moves the floor check out of Go).

**Files to modify:**
- New `internal/retention` package: config type, parser, validation, pending
  shorter-period logic over `state.KV`.
- `internal/config`, `internal/appbuild/projectfiles_sqlite.go`: load the file.
- `internal/jobs/jobs.go`, `pgqueue.go`, `memqueue.go`: `Job.RunAfter`.
- `internal/audit/sqlaudit/prune.go`: seq cap per call.
- `internal/audit/filesystem.go` or a new file: fs day-file pruning.
- New `internal/appbuild/audit_retention.go`: job registration and wiring.
- `internal/cli/retention.go`, `internal/cli/kong.go`: report command.
- `rela init` template; `docs-project` guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- `retention.yaml` (operator, repo): known keys only, unknown keys refused;
  periods by an allowlist of units, whole numbers above zero. Invalid at boot
  fails boot; invalid at runtime keeps the last good config.
- `RELA_RETENTION_ALLOW_SHORT_AUDIT` (server env): exactly `1` enables it.
- fs audit filenames: exact `YYYY-MM-DD.jsonl` pattern inside an `os.Root`.

**Security-Sensitive Operations:**
- Deleting audit rows and files: floor, env opt-out, 7-day delay, capped
  `Prune` keeps the chain verifiable, one audit record per run with counts.
- File deletion: `os.Root`, `Lstat`, no path from config.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see Acceptance Criteria above.

**Edge Cases:**
- Empty file, absent keys: no job work, nothing deleted.
- `keep` exactly 1095d: allowed without opt-out.
- Prune with zero rows past the cutoff; with more rows than one capped call.
- Shortening then lengthening within the 7 days: the pending change is
  dropped.
- Two servers: one run at a time through the idempotency key.
- Broken chain: `ErrChainBroken` logged at error level, nothing deleted.

**Negative Tests:**
- `keep: 0d`, `keep: -1d`, `keep: 1.5y`, `keep: 10x`, unknown key: refused.
- `keep: 30d` without the env: refused.
- fs: symlinked audit dir, `../` names, non-matching names: untouched.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- First prune of a long backlog is slow: capped calls and re-enqueue.
- Many idle tenants: the sweep handles about 2880 a day; documented.
- `Job.RunAfter` is a new jobs API: covered by the jobs conformance tests.

Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs-project guide "Retention" (new)
- [x] CLI reference: `rela retention report`
- [x] `rela init` template comment

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-RIUUM33, RR-STJH4ZT, RR-GGR7YGW, RR-I4ZJ07I,
RR-YWQVLY8, RR-OC6D8GF, RR-ZKTL85L, RR-F32INX7 (history findings moved to
TKT-5OEBSQS).
