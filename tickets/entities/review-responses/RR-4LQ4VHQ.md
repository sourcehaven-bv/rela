---
id: RR-4LQ4VHQ
type: review-response
title: Upload inside the transaction holds a connection
finding: The upload now runs in the write transaction, holding a pool connection and risking idle-in-transaction timeouts.
severity: significant
resolution: placeObject sets idle_in_transaction_session_timeout to 0 locally. The connection cost is accepted and documented in blob.go\; the bytes are in memory so only bucket latency counts. A reservation table was rejected as more moving parts for the same guarantee.
status: addressed
---
