---
id: BUG-110GMKG
type: bug
title: Audit tests read the database log before the writer is done
description: The wiring tests that count audit records took two equal reads 100 ms apart as proof that the background audit writer had finished. A slower writer makes them miss records, and CI fails on unrelated PRs.
priority: high
effort: xs
why1: The test helper returned the audit log before the background writer had stored the two denied writes.
why2: The helper took two reads 100 ms apart with the same non-zero count as proof that the writer was done. On a loaded runner the writer took longer, so the old count looked settled.
why3: The audit sink has no signal that a test can wait for, so the helper guessed from timing.
why4: The writer stores a record within a few milliseconds on an idle machine, so the guess held locally and in most CI runs.
why5: There was no shared way for a test to wait for the audit queue. Each package wrote its own wait with sleeps.
prevention: Tests read the database audit log through backendtest.AuditRecords, which waits for a marker record in the same queue. It uses no settle time.
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Symptom

`TestRecords_MutableChangeGatedThroughPolicy/update_on_only_some_faces_is_forbidden`
failed in the CI job "Postgres Backend (wiring)" on a PR that only changes
ticket text:

```text
records_mutable_acl_test.go:209: "[]" should have 2 item(s), but has 0
```

## Cause

On PostgreSQL and SQLite, `sqlaudit.Sink` queues some audit records, such as a
denied write, and one goroutine stores them. The test helper `settledSQLAudit`
read the log every 100 ms and stopped at two reads with the same non-zero count.
When the writer needs longer than 100 ms, the count from before the write looks
settled. The test then reads the log without the new records.

No record is lost in production code. The sink stores its queue in order,
retries a failed batch, logs each record it drops, and drains the queue when it
closes. The CI log has no `audit.write_failed` line.

## Reproduction

Add `time.Sleep(700 * time.Millisecond)` before `s.append(ctx, batch)` in
`Sink.run`, then run:

```bash
RELA_TEST_DATABASE_URL=postgres://... RELA_TEST_DATABASE_REQUIRED=1 \
  go test -race -tags postgres -run 'TestRecords_Mutable' ./internal/appbuild/
```

## Fix

`backendtest.AuditRecords` queues a marker record and waits until the marker is
stored. The queue is stored in order, so every record queued earlier is then
stored too. This also proves that a record was not written, which waiting for a
count cannot do. The marker is left out of the result.

The helper replaces `settledSQLAudit` and the two fixed sleeps in
`tenantAuditRecords` in `internal/tenant`, which could miss a late extra record.
`TestSession_HandoffAndClaim` no longer polls around the helper.
