---
id: RR-60HQ6DT
type: review-response
title: Misleading error wrap and missing tests
finding: Reservation and query errors were reported as upload errors\; the Store.Tx path and reservation expiry had no tests.
severity: minor
resolution: Reservation errors say reserve. TestObjectStorageInsideTx now checks the collector skips an upload held in a transaction\; reservation tests added.
status: addressed
---
