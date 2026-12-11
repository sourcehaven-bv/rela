---
id: RR-4LQ4VHQ
type: review-response
title: Upload inside the transaction holds a connection
finding: The upload now runs in the write transaction, holding a pool connection and risking idle-in-transaction timeouts.
severity: significant
resolution: Replaced by reservations. A writer commits a reservation row, uploads with no transaction open, then claims the reservation and writes the row in one transaction. Only writes inside Store.Tx upload under the lock.
status: addressed
---
