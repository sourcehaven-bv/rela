---
id: RR-DHEE2A9
type: review-response
title: Failed prime causes per-row store calls
finding: primeRowRefs left unanswered types unprimed, so each row asked the store again on a gate error.
severity: significant
resolution: Unanswered types are memoized as unreadable; TestPrimeRowRefs_OneStoreCall pins one call per page with and without a failed batch.
status: addressed
---
