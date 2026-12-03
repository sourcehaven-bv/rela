---
id: RR-882I7QS
type: review-response
title: Version read failure after a committed write
finding: A 500 would make a client retry a create that succeeded.
severity: minor
resolution: Answer 201 without relations_version and log the error.
status: addressed
---
