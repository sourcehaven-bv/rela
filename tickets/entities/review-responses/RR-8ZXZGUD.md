---
id: RR-8ZXZGUD
type: review-response
title: Stale storetest case; no backend case for related grant on faced rows
finding: visiblesearch.go said a related() condition never holds on a named face; no conformance case pinned the new form on pgstore.
severity: minor
resolution: Corrected the comment and added two FacedRowsAndInheritedHolder cases (no face test; served fallback face); both pass on pgstore locally.
status: addressed
---
