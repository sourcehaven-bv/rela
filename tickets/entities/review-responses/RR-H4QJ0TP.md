---
id: RR-H4QJ0TP
type: review-response
title: Anonymous callers share job output
finding: Ownership by SameIdentity lets every anonymous caller read each other's jobs.
severity: critical
resolution: The job id is 128 random bits and never listed, so for the one anonymous identity it is the capability; recorded in the threat model. Modes with sign-in refuse anonymous callers at the edge.
status: addressed
---
