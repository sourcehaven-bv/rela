---
id: TKT-D9X6JEU
type: ticket
title: 'Concurrent write transactions on postgres: serializable isolation with retry'
kind: enhancement
priority: medium
effort: xl
tags: needs-design
status: backlog
---

## Description

Replace the per-schema write advisory lock in `pgstore.Tx` with postgres
SERIALIZABLE isolation and retry the whole transaction on a serialization
failure (SQLSTATE 40001) or deadlock (40P01). Writes in one tenant then run
concurrently, and postgres detects read-then-write conflicts itself.

## Why

Every write Tx in a tenant takes `writeAdvisoryLockKey`, so all writers of a
tenant wait for the slowest one. That caps throughput, and it makes any work
inside a Tx (such as in-transaction triggers, TKT-4FM1L5K) block every other
writer.

## What relies on the lock today

- The `store.Transactor` contract itself (DEC-8UIL0): "serialized against
every other writer and every other Tx".
- `unique:` scan then write (backstopped by the partial unique index).
- Folded id uniqueness on create and rename.
- Relation cardinality: count then write.
- Flow runs: `per_subject: one` and the edit ceiling (`appbuild/flowruns_tx.go`).
- Records appended in a write (`appbuild/records_tx.go`).
- Soft delete of a family: re-read and re-authorize.
- Row-dependent ACL recheck inside the Tx.

Each must keep its guarantee under SERIALIZABLE; add a concurrency test per
invariant on postgres.

## Design

1. `pgstore.Tx` begins `ISOLATION LEVEL SERIALIZABLE` and takes no write lock.
Single writes outside a Tx run serializable too.
2. Retry at the Tx boundary with jittered backoff and a bounded attempt
count; the error after the last attempt maps to a conflict response.
3. Everything inside a Tx must be safe to run again: no outside effects (the
jobs deferral collector and after-commit hooks already cover this), no state
captured outside the callback.
4. Rewrite the `store.Transactor` contract: atomic and serializable, may
retry fn; fs, memory and sqlite keep their single-writer behaviour.
5. All reads that a check depends on go through the Tx view (already the
rule), so postgres sees them as predicate reads.

## Depends on

- Audit chain lock taken at the end of the Tx.
- Exact change-listener catch-up (xid8 + pg_snapshot_xmin).

## Before code

Threat model and design review. Measure retry rates under a concurrent write
benchmark before and after.
