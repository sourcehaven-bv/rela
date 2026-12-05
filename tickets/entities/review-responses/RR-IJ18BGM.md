---
id: RR-IJ18BGM
type: review-response
title: Gate fault silently yields null keys
finding: relationGroupTargets used servedIDsErr, which treats a gate error as not served.
severity: minor
resolution: servedIDsStrict, returning errListLoad, as relation filters do.
status: addressed
---
