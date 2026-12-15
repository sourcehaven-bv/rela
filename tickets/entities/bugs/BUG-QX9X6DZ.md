---
id: BUG-QX9X6DZ
type: bug
title: Closing the services can lose the last audit records on SQLite and Postgres
description: Services.Close closes the database before the audit sink has written its queue. The records still in the queue are lost, and Close waits 10 seconds.
priority: high
effort: xs
why1: The audit sink wrote its queue to a database that was already closed, retried for 10 seconds and gave up.
why2: Services.Close closed the sink last. The search closer closes the database on SQLite and the connection pool on Postgres, and it came first. A single-store rela-server did not call Close at all.
why3: The order was chosen so that every writer of audit records has stopped. That the sink itself needs the open database was not considered, and nothing tested a close with records still queued. The server skipped Close because the operating system frees its files anyway, which was true before the audit log had a queue.
why4: The database audit log (TKT-USQBMG6) tested the sink and its wiring apart, and the tests waited for the rows before they closed the services.
why5: Nothing states which parts of the services need the database until they have stopped. The close order is a list of steps whose dependencies live in comments, and only a test that closes under load shows a wrong one.
prevention: TestCloseWritesQueuedAuditRecords closes the services with 500 records queued and counts them after a new start, on SQLite and Postgres. TestMain_ClosesTheServicesOnStop stops a SQLite server through its entry point and checks that the refused writes are on record.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Reproduction

On develop at 3a12696fa, with the SQLite or the Postgres build:

1. Open a project and cause an audit record outside a transaction, such as a
refused write.
2. Close the services at once.

After 10 seconds the log says `closing the audit sink failed` and how many
records `were not written`. They are missing when the project is opened again.
It is a race: on SQLite one run in three lost a single record. With 500 queued
records every run on both databases lost some.

## Effect

A single-store `rela-server` never closed its services at all. It exited with
whatever was still queued, without a message.

A process that stops can lose its last audit records, such as those of refused
writes. A record that is part of the write's own transaction is not affected.

## Limits that remain

Records can still be lost when the process is killed, when writing the queue
takes more than 10 seconds, when closing the server takes more than 15 seconds,
or when a request records after the services have closed.
