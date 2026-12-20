---
id: RR-G2HZYJ6
type: review-response
title: Extra query per generated id in a transaction
finding: Each HighestReserved call ran a schema query while the lock was held.
severity: significant
resolution: pgstore.SameStore compares the store instance without a query.
status: addressed
---
