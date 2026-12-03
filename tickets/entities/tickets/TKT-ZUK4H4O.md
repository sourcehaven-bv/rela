---
id: TKT-ZUK4H4O
type: ticket
title: Publish @sourcehaven-bv/rela-client to npm from release.yml
kind: chore
priority: medium
effort: s
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Publish `@sourcehaven-bv/rela-client` (`frontend/packages/rela-client`) to npm
from `release.yml` on every stable release tag, with npm provenance. The package
version equals the server version: tag `v26.12.0` publishes `26.12.0`. Follow-up
of TKT-FGUNTSW.

## Scope

In scope:

- Two new jobs in `.github/workflows/release.yml`: `npm-pack` and
`npm-publish`.
- `repository` field in the package's `package.json` (provenance and trusted
publishing require it to match the GitHub repository).
- A "Versions and releases" section in the package README and an npm section
in `docs/releasing.md`.

Out of scope:

- Prerelease tags (`-alpha`). They are not published to npm.
- npmjs.com settings. The user configures them; the PR lists the steps.
- The first publish. A trusted publisher can only be configured for a package
that already exists on the registry, so the user publishes once by hand.

## Approach

1. Both npm jobs run only when all of these hold: the repository variable
`NPM_PUBLISH` is `true`, the released tag has no `-` suffix, and the run's ref
is that tag (`github.ref == refs/tags/<tag>`). The variable keeps releases green
until the npm setup is done. The ref check keeps provenance honest: it records
the run's ref and commit.
2. `npm-pack` (needs `release`, `contents: read`, no `id-token`): check out
the tag, `npm ci --ignore-scripts` in `frontend`, validate the version against
`^[0-9]+\.[0-9]+\.[0-9]+$`, `npm pkg set version=$VERSION` in the package
directory, then typecheck, unit tests, build and `npm pack --ignore-scripts`. It
uploads the tarball (7 days) and exposes its sha256 as a job output.
3. `npm-publish` (needs `npm-pack`, only `id-token: write`, environment
`npm`): no checkout and no install. Node 24 (bundles npm 11.19); the job fails
if npm is older than 11.5.1. It downloads the artifact by exact name into an
empty directory, requires exactly one file, checks the sha256 against the
`npm-pack` output, then skips if `npm view name@version` prints exactly that
version, proceeds on E404 and fails on any other error. Then `npm publish
<tarball> --provenance`.
4. Actions in both npm jobs are pinned to commit SHAs.
5. The version comes from `needs.release.outputs.tag` and travels through
`env:`, never `${{ }}` inside a `run:` block.
6. The first publish (`0.1.0`, never a CalVer version) is done by hand, because
a trusted publisher needs an existing package.

Alternatives considered:

- Long-lived `NPM_TOKEN` secret: rejected. A token is reusable from anywhere
until revoked and readable by any step in the job. OIDC gives a short-lived,
single-workflow credential.
- One job that builds and publishes: rejected. `npm ci` runs third-party code
(several hundred frontend dependencies). Keeping the OIDC permission out of that
job means a compromised dependency cannot mint a publish credential.
- `npm version --no-git-tag-version`: works, but in a workspace it also
touches the root lockfile. `npm pkg set version=` changes only the package's
`package.json`.

## Threat model: publishing to npm

Assets: the right to publish `@sourcehaven-bv/rela-client`; the integrity of the
published tarball; users who install it.

| Threat | Mitigation |
| --- | --- |
| Stolen long-lived publish token | No token. Trusted publishing (OIDC). After setup, the package setting "Require two-factor authentication and disallow tokens" blocks token publishing. |
| Publish from another workflow, branch or fork | The trusted publisher is bound to `sourcehaven-bv/rela`, workflow `release.yml` and environment `npm`. The environment allows only `v*` tags, and the jobs run only when the run's ref is the released tag. Forks get no `id-token` for this repository. |
| Compromised build dependency mints a credential | `id-token: write` exists only in `npm-publish`, which installs nothing and runs no package scripts. `npm ci` and `npm pack` run with `--ignore-scripts`. |
| Tampered tarball between jobs | Other jobs in the run (`release`, `desktop`) run install scripts and could upload an artifact. `npm-pack` publishes the tarball sha256 as a job output, which only its own steps can write; `npm-publish` refuses a file that does not match. Provenance records the run, commit and workflow. |
| Moved or compromised action tag | Actions in the npm jobs are pinned to commit SHAs; Dependabot updates them. |
| Cache poisoning | The npm jobs do not use the `actions/setup-node` cache. |
| Shell injection through the tag | The version is read from `env`, validated by an allowlist regex, and never interpolated with `${{ }}` in a `run:` block. |
| Wrong version published or overwritten | npm refuses to overwrite an existing version. The job skips a version only when the registry reports exactly that version; any other registry error fails the job. |
| Prerelease becomes `latest` | Prerelease tags are not published. |
| Secrets or extra files in the tarball | `files` in `package.json` limits the tarball to `dist` and `bin`. |

Residual risks:

- Anyone with write access who can push a `v*` tag can publish. That is the
same trust boundary as the GitHub release binaries. A tag ruleset limited to the
release app and admins would narrow both; that is a separate change.
- A late rerun of an older tag moves the `latest` dist-tag back. Tags are cut
in order and a rerun skips an existing version, so this needs a version that was
never published; accepted.

## Acceptance criteria

- A stable tag publishes `@sourcehaven-bv/rela-client@<tag without v>` with a
provenance attestation.
- A `-alpha` tag publishes nothing to npm.
- Rerunning the workflow for a tag already on npm succeeds without publishing.
- The publish job has `id-token: write`; no other job in `release.yml` has it.

## Test plan

- `actionlint` on the workflow.
- Run the pack steps locally: `npm ci --ignore-scripts`, set version, build,
`npm pack`, and check the tarball contents and version.
- `npm publish <tarball> --dry-run` locally. A dry run skips the OIDC
exchange and signing, so the live publish is verified on the first stable tag
after the npm setup: `npm view <name>@<version> --json` shows
`dist.attestations`, and `npm audit signatures` passes.
