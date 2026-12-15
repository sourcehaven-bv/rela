---
id: TKT-IYL1BI4
type: ticket
title: Refuse to start when the secrets file is readable inside the sandbox
kind: enhancement
priority: medium
effort: s
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

Follow-up to TKT-CJHG1R8 (review response RR-TIF2ATB). On Linux every sandboxed
command can read /usr, /bin and /lib and the operator read paths. A project
under one of them, such as /usr/src/app, exposes its .rela/secrets.yaml to every
converter, and an entity body can embed that file in an export.

As a failsafe, the startup check that already refuses operator read paths
covering the project also refuses when a secrets file of the project
(.rela/secrets.yaml, or the systemd credential) lies under a path the sandbox can
read. The error points to systemd credentials. macOS does not confine reads, so
the check does not apply there.
