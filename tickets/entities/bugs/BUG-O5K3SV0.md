---
id: BUG-O5K3SV0
type: bug
title: Error output of a command run has no size limit
description: The stderr buffer of a command run and the error text of a command job had no size limit, and a very long output line could make the command hang.
priority: low
effort: s
why1: The stderr reader appended every line to a buffer without a limit, and the job stored that text as it was.
why2: The limits of a job were applied only where a job adds an output line, not to the error text or to the code that reads the process.
why3: The plan promised bounded memory, but it listed only lines and files, and no test ran a command with very large output.
why4: The error text goes both to the output lines, which have a limit, and to its own field, so the field looked covered.
why5: Limits on process output sat with the code that stores it, not with the code that reads it, so each new field had to add its own.
prevention: TestRunCommand_StderrIsBounded and the tests beside it check each limit. Two of them run commands with 3 MB of output.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

A command job promises bounded memory: 1,000 lines of 4 KiB. The error text of a
failing command was outside that limit. All of stderr went into a buffer, and
then into the job, which returns it on every read and keeps it for 15 minutes.

Reading the same path showed four related faults:

- A line over 64 KiB on stdout or stderr stopped the reader. The rest of the
output was lost, and the command hung when that output filled the pipe. For
stdout, a cancel did not end it either.
- A kept 4 KiB line could hold on to the 64 KiB line it was cut from.
- One run could create download tokens without a limit.
- Stderr with only blank space gave an empty error text.

## Fix

- The run keeps the last 64 KiB of stderr, and a job keeps at most 64 KiB of
error text. The end is kept, because the cause of a failure comes last. A cut
text starts with `[earlier output cut]`.
- A stdout line is read up to 64 KiB. The rest is read and dropped, so the
command goes on. A cut line ends in `[line cut]`.
- One run gets at most 1,000 download tokens, each with a label of at most
4 KiB.
