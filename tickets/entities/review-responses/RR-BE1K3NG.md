---
id: RR-BE1K3NG
type: review-response
title: Reserving an id is a check followed by a write
finding: Two proposers that plan at the same time can get the same id.
severity: significant
resolution: Append refuses a create whose id another live changeset creates.
status: addressed
---
