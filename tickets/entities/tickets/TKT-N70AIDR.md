---
id: TKT-N70AIDR
type: ticket
title: Update stale gitleaks ignore entries after the history rewrite
kind: chore
priority: medium
effort: xs
tags: security
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

The scheduled security scan reports ten gitleaks findings (GitHub issue 274).
Eight of them were triaged before and have an entry in `.gitleaksignore`.

Each entry is a fingerprint that starts with a commit hash. None of the recorded
hashes exist in the repository any more, because the history was rewritten after
they were recorded. The entries match nothing, so the findings came back. The
other two findings are in the vendored mermaid bundle, which had no entry.

The scan reads the full history. Changing or deleting a file does not clear its
finding, so an ignore entry is the only fix for a false positive.

## Acceptance criteria

1. Every finding is judged on its own value. None is a real credential.
2. Each false positive has one entry with a reason. No rule or directory is excluded.
3. gitleaks, run with the workflow's arguments on a fresh clone, reports no findings.
4. The header of `.gitleaksignore` says that a history rewrite makes the entries stale.
