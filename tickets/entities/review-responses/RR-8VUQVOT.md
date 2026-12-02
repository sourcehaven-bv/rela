---
id: RR-8VUQVOT
type: review-response
title: ListQuery Owner and Owners together are ambiguous
finding: The plan adds Owners to ListQuery next to Owner without saying what both set means, nor bounding the set at the store.
severity: significant
resolution: A backend rejects a query with both set (ErrInvalid); sqlrecords rejects a set over its chunk size; the Service caps at 100 owners.
status: addressed
---
