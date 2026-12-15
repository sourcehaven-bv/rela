---
id: TKT-NOELOHV
type: ticket
title: Correct the BlobSweep godoc bound for object removal
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The godoc of `BlobSweep` says the bytes of a deleted or replaced attachment
leave the bucket "within one interval". The sweep also skips objects younger
than the minimum age, so the bound is one interval plus the minimum age (GitHub
issue 308). A failed run or a busy object waits for the next run. The guide and
`s3cfg` already state the correct bound.

## Acceptance criteria

1. The `BlobSweep` godoc names the minimum age.
2. No other file gives the shorter bound.
