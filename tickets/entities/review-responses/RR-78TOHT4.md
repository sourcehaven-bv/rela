---
id: RR-78TOHT4
type: review-response
title: BaseVersion lets a proposer test guesses of hidden values
finding: Plan returned an unkeyed hash of the raw row. Someone who knows all other fields can find a hidden value offline.
severity: critical
resolution: No version for a patch. For a delete it is server-only data that no API, tool or error shows.
status: addressed
---
