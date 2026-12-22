---
id: TKT-B2XN98B
type: ticket
title: Weekly mutation sweep that files issues for unguarded code
kind: enhancement
priority: medium
effort: m
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

## Goal

Find logic in security-critical packages that no test guards, and file a GitHub
issue when a new unguarded spot appears.

## Why weekly and not on pull requests

- A run takes minutes per package.
- Many survivors are harmless: some mutants do not change behaviour at all.
- A survivor in merged code is not a defect of the PR in flight. The same
reasoning keeps govulncheck and the fuzz sweep off the PR path.

## Parts

1. `tools/mutsweep` (Go, with tests) and `tools/mutsweep/cmd/mutsweep`.
   - Runs gremlins at a pinned version from its own `go.mod`, one package at a time,
and reads its JSON result. Output goes by default to a temporary directory
outside the module, because gremlins drops to one worker when files in the
module change.
   - An *unguarded* mutant is one with any status except KILLED or NOT VIABLE:
LIVED, NOT COVERED, and every status without a verdict, such as TIMED OUT. So
none of these can look like a pass.
   - A mutant is identified by file, function, operator, the text of its source
line, and a counter for equal lines. The gremlins id only has a counter per
function, so an edit could move an accepted id to different code.
   - Compares with `tools/mutsweep/baseline.json`, the accepted backlog. A
mutant outside the baseline is a finding.
   - Writes `<package>.json` with status `clean`, `findings` or `no-verdict`, and
`<package>.md`, the issue text. Lists baseline entries that can go.
   - `no-verdict`: gremlins failed, nothing was tested or killed, or more than 5%
of the tested mutants are new ones without a verdict, more than 5% do not
compile, or more than 25% of the baseline (and over 10 entries) is gone at once.
`-allow-shrink` accepts the last case in an update.
   - `-update` rewrites the baseline, and refuses after `no-verdict`.
   - Flags: `--confirm-kills=1` so that a random kill does not count,
`--retry-timed-out`, `--workers=2 --test-cpu=1`. Test helper packages are
excluded.
2. `scripts/mutation-issues.sh`: one issue per package, matched by label and
exact title. Creates, edits (with a comment when the set of findings changes) or
closes. It closes only on an explicit `clean`. A failed lookup is an error,
never "no issue". One failed package does not stop the others.
3. `.github/workflows/mutation-sweep.yml`: weekly and manual. A matrix with one
job per package, then one filing job that also runs when a sweep job failed.
Uses a `concurrency` group. The filing job runs only on the default branch.
4. `just mutation-sweep [packages]`.

## Limits

- Only the package's own tests run. A finding may be caught by a test in
another package. Security packages should still pin their own rules.
- Code behind the `postgres` and `sqlite` tags is not mutated.
- The counter for equal lines can move an accepted entry to a new equal line in
the same function.
- An edit to a line that holds a baseline entry reports that entry as new.

## Threat model

| Asset or path | Threat | Measure |
|---|---|---|
| `GITHUB_TOKEN` with `issues: write` | Mutated code, a test or a dependency reads the token | Separate jobs. The sweep job has a read-only job token, `persist-credentials: false` and no token in the environment of the step that runs mutated code. The filing job runs no Go code |
| Third-party tool | A changed or malicious gremlins release | Version and hashes in `go.mod` and `go.sum` of `tools/mutsweep/gremlins`, and no write token |
| Go build cache | The sweep plants entries that the release job restores | No step of the sweep job writes a cache. A tool that takes over the runner might still reach the cache service; accepted |
| Report content | A compromised sweep forges a report | The filing job strips control characters, breaks mentions, and reads a report only from the artifact named after its package. A tool that takes over the runner could still forge a verdict or an artifact. Accepted: the result is a wrong issue text or a wrongly closed issue |
| Report text into the issue | Shell injection | Text goes through files and `--body-file`. Package names come from the workflow, not from the artifact |
| Real issues | A manual run on another branch rewrites or closes them | The filing job requires the default branch |
| Public repository | An issue shows where access rules lack tests | Accepted. Code, tests and tool are public, so anyone can make the same list. A finding is a missing test, not a vulnerability. The issue asks to contact the maintainers privately |
| Silent failure | A broken sweep looks clean | `no-verdict` fails the run and leaves issues as they are. A missing report counts as `no-verdict` |
| Runner time | A mutant loops forever | Timeout per mutant and per job |
