---
id: BUG-80FBV00
type: bug
title: A cancelled command run waits for child processes that hold its pipes
description: Cancelling a command run stops only the shell. The run ends when every child process has closed stdout and stderr.
priority: low
status: backlog
---

## Description

`runCommand` in `internal/httpapi/commands.go` reads stdout and stderr to the
end before it calls `Wait`. A cancel or the 30 minute limit signals only `sh`.
When a child process such as `sleep 60` still holds the pipes, the run stays
active and keeps its job slot until that child ends.

A possible fix is to start the command in its own process group and signal the
group, as `internal/cmdexec` does.
