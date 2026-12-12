---
id: PLAN-OUZYXLB
type: planning-checklist
title: 'Planning: Lua rela.detach_file: remove a file from a file property'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `rela.detach_file` wherever `rela.attach_file` exists (actions,
schedules, flow steps, background automations). Single-file and multi-file
properties, on a named face. Out: clearing a file property through
`rela.update_entity` (rejected: it would reverse the attachment/entitymanager
dependency and fail inside transactions); an `all = true` option; a
`rela.list_attachments` read binding.

**Acceptance Criteria:**
1. A script that may update the face removes the file; the result is its
name; the write is audited as an update (httpapi test).
2. A named file that is not there returns "" and writes nothing (httpapi test).
3. A denied, hidden, absent or non-file target returns nil and a message and
leaves the file (httpapi tests); a denial is audited.
4. On a faced entity, removing from draft keeps bytes published shares; a
bare id is refused (httpapi face test).
5. Inside a store transaction it raises (lua test).

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small binding over an existing service method)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: mirrors the in-repo attach_file binding)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (small change; design discussed with the user first)

**Existing Solutions:** `attachment.Service.DetachFile`
(internal/attachment/service.go) already does the work for MCP
`delete_attachment`: attachment lock, re-authorization, stamp through the
entitymanager, bytes dropped only when no face references the key.
`rela.attach_file` (internal/lua/attachfile.go, internal/httpapi/attach_file.go)
gives the binding and wiring pattern.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Consumer-side `lua.FileDetacher`; `httpapi.fileDetacher`
runs `bindScriptRequestState`, `scriptWriteTarget` (same preflight as the HTTP
DELETE) and `Service.DetachFile`; `appbuild.detachFileHolder` late-binds it for
schedules, flow steps and background automations; the action handler gets it
like `attachFile`. Alternatives rejected: `update_entity` clearing (see Scope),
a flows.yaml `detach:` output (runs inside the write).

**Files to modify:** internal/lua/{detachfile.go,deps.go,runtime.go},
internal/httpapi/{detach_file.go,app.go,write_handler.go,actions_ops.go},
internal/appbuild/{detachfile.go,appbuild.go}, internal/dataentrywire/wire.go,
docs-project/entities/guides/GUIDE-lua-scripting.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Threat model. Inputs are script-supplied
strings: entity address, property, filename. The address is parsed by
`entity.ParseAddress`; a malformed one answers "not found". The property must be
a declared file property the principal can see. The filename is only compared
against the face's own value; it never reaches a path. Wrong shapes raise a Lua
error.

**Security-Sensitive Operations:**
- Removing a file (destructive): row read gate, hidden-property check,
locked-entity check, `update` on the face, field-write affordance, then the
service re-authorizes under the attachment lock. Denials are audited.
`rela.bypass_acl` does not carry the binding.
- Cross-face bytes: deleted only when no other face references the key, so
a writer on one face cannot destroy another face's file.
- Existence oracle: hidden and absent targets answer the same message.
- Errors that may name internals go to the log; the script gets a generic
message.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See the acceptance criteria; each names its test.

**Edge Cases:** No filename with 0 or several files: refused with "no file to
detach". Concurrent writers: serialized by the attachment lock (ErrBusy mapped
to a retry message). Unbound identity outside a request: refused.

**Negative Tests:** No update grant, hidden entity, missing entity, non-file
property, bare id of a faced entity, unbound ctx, inside a transaction,
malformed arguments.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Low. The destructive step is an existing, tested service method; the
new code is a thin binding. Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/lua-scripting.md (from GUIDE-lua-scripting): new
`rela.detach_file` section.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** No critical or significant findings. Two minor test
gaps, both addressed (see the ticket's review responses).
