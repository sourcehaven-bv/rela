---
id: RR-MQBRBYM
type: review-response
title: Four converted sites lack budget tests
finding: readableViewIDs, gateLoadedEntities, conflictsReadable and primeRowRefs had no test against a per-type regression.
severity: significant
resolution: TestRowGate_HTTPAPIOneStoreCall covers the three httpapi sites; TestPrimeRowRefs_OneStoreCall covers primeRowRefs.
status: addressed
---
