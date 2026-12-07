---
id: RR-2KF867E
type: review-response
title: schema field set to empty string
finding: schema was set to an empty string for versions without a hash.
severity: nit
resolution: schema and current_schema are left out when the version records no hash.
status: addressed
---
