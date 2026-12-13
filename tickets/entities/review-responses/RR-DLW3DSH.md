---
id: RR-DLW3DSH
type: review-response
title: The base of a second patch of one property is undefined
finding: With the stored value as base, a second patch conflicts with the first one of its own changeset.
severity: significant
resolution: The base is the planned value. Apply compares only the first base of a folded chain.
status: addressed
---
