---
id: RR-UEYLU5I
type: review-response
title: Blank output after the cause and CRLF in stderr
finding: More than 64 KiB of blank lines after the cause leaves only the mark. A CR at a line end in stderr is no longer removed.
severity: nit
reason: Both are rare, stay within the limit and do not break a run.
status: wont-fix
---
