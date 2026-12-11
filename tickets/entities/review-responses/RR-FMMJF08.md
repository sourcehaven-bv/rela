---
id: RR-FMMJF08
type: review-response
title: SET LOCAL outlives the savepoint
finding: Turning off idle_in_transaction_session_timeout inside Store.Tx affected the whole outer transaction.
severity: minor
resolution: The SET LOCAL is gone\; no transaction stays open for an upload outside Store.Tx.
status: addressed
---
