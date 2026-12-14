---
id: PLAN-R1LW8F4
type: planning-checklist
title: 'Planning: Command jobs: run a command in the background and follow it live'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `internal/httpapi/live_jobs.go` (job store and routes), the shared
`runCommand` extracted from the stream route, the `_jobs/{job}` live path, App
stop, tests, the API reference.

Out: jobs shared across rela-server processes (a job is node-local; its id
answers 404 elsewhere); listing jobs; command file downloads beyond the existing
token route.

**Acceptance Criteria:**
1. Owner only (`TestLiveRoutes_JobProgressFramesItsOwnerOnly`: bob gets 404;
`TestCommandJobs_KeptJobsAreBounded`: another identity gets nil).
2. Paged output (`TestCommandJob_ViewPagesOutput`).
3. Retention (`TestCommandJobs_KeptJobsAreBounded`).
4. Lifetime (`TestCommandJobs_StopEndsJobs`).
5. Owner-only live frames (`TestLiveRoutes_JobProgressFramesItsOwnerOnly`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:** the command stream route (`handleCommandExec`): the
authorizer, the stdin builder, the process handling (SIGINT then kill after
`cancelGrace`), file tokens; the wake topics of TKT-4YF11NP for live frames.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `runCommand` runs a command and calls `emit` per
message; the stream route writes SSE, a job appends to its tail. Jobs live in
`commandJobs` with running and kept caps; `runContext` detaches from the
request, ends at `jobMaxDuration` or on `stop`.

Alternatives rejected: jobs in `state.KV` for every process (per-line writes for
streaming output; the uniform 404 on another process is enough for a UI that
keeps its session on one server, and is documented); a job queue on `jobs.Queue`
(a command is an operator script run on request, not a background side effect of
a write).

**Files to modify:** `internal/httpapi/live_jobs.go`, `commands.go`,
`command_handler.go`, `app.go`, `api_v1.go`, `livepath_routes.go`,
`requeststats.go`, tests, `docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `command` must name a configured command; the
context ids are validated as on the stream route; a job id must be base64url of
16 bytes; `after` a non-negative integer.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A caller runs a command they may not run. | The same authorizer as the stream route, before anything runs (403). |
| A caller reads or cancels another's job. | Every job route checks the owner (SameIdentity) and answers the uniform 404 otherwise. For the anonymous identity of open mode the id is the capability: 128 random bits, never listed. |
| Runaway processes. | A job ends at 30 minutes or when the App stops (SIGINT, then kill after the grace). |
| Memory. | At most 1,000 lines of 4 KiB, 64 KiB of error text and 50 files per job; at most 8 kept jobs per identity and 64 in all. |
| Load from live followers. | A job wakes only its own topic; followers replay under the round cap and budget; `after` lets a client read only new lines. |
| Several instances. | A job lives in the process that started it; another process answers the uniform 404 (documented). |
| A side effect outside jobs.Queue (.agents/rules/jobs.md). | A job runs the same operator-authored command the stream route already runs inline on request; it is not a side effect of a write path, and it is bounded by the running caps and the deadline. Accepted exception. |
| A job id leaks. | The id is shown only in the owner's answers and live frames; the access log replaces it with a placeholder (route words); the stream route refuses client exec ids with the job prefix, so a stream cannot replace a job's cancel entry. |
| Command output leaks secrets. | Unchanged from the stream route: the operator's script decides its output; the caller is authorized for the command. |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test; the live test runs a real
command through the router.

**Edge Cases:** `after` past the end; a job past `jobKeep`; start after stop.

**Negative Tests:** another identity's reads; start after stop; bad job ids
(refused live paths).

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** process leaks; mitigated by the deadline and stop. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `docs/data-entry/api-reference.md`: command jobs.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-GKUI5SK, RR-H4QJ0TP, RR-CLJ9MYK, RR-7AD2I2W,
RR-VRGQAAF (addressed by the redesign)

Disclosure: a first version was written during the Halyard port; its design
review led to this redesign before the PR.
