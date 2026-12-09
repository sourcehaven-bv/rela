---
id: RR-Z5FD6E3
type: review-response
title: Nested-write guards relied on the Go type
finding: attach detected Store.Tx by asserting pgx.Tx, and NewBlobMaintenance accepted a transaction, so a wrapper could commit no reservation.
severity: minor
resolution: attach now takes s.txPending != nil from the store\; NewBlobMaintenance rejects a pgx.Tx.
status: addressed
---
