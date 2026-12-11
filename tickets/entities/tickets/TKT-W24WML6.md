---
id: TKT-W24WML6
type: ticket
title: Remove the rela-headless-* release archives
kind: chore
priority: low
effort: xs
status: backlog
---

## Description

TKT-ZKO3QA8 made `rela-server` headless and kept the `rela-headless-sqlite` and
`rela-headless-postgres` archives for one more release. Their binaries are the
same as `rela-server-sqlite` and `rela-server-postgres`.

In the release after the one that ships TKT-ZKO3QA8, remove the two builds and
archives from `.goreleaser.yaml`, their `check_absent` lines in `release.yml`,
the release-notes paragraph that announces the removal, and the paragraph in the
postgres and sqlite backend guides.

Done when a release snapshot has no `rela-headless-*` archive.
