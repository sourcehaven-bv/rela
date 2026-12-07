---
id: TKT-3I0KHYU
type: ticket
title: Detect and repair attachment rows that name a missing object
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

Object garbage collection deletes under per-object advisory locks, but two cases
can still remove an object a committed row names (RR-WFEV2B9 or its sibling in
TKT-VCE30IJ, and the residual risk in the protocol comment of
`internal/store/pgstore/blob.go`):

- a DeleteObjects request that times out may still be carried out by S3
after the collector rolled back and released its locks;
- the collector session is killed or its connection drops during the
delete request.

In both cases a writer can reuse the old object (same bytes, so the same key),
commit its row, and then lose the object.

Add a verify/repair step to `rela db blobs` that finds rows whose object is
missing and reports them, and re-uploads when the bytes are still available (for
example from another row in the database). Consider running the check for the
keys of a failed delete batch right after the failure.
