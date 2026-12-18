---
id: RR-TB166AM
type: review-response
title: An outgoing edge beside branches would be dropped
finding: readBranches uses only the branches when a read has them. No read has both today.
severity: minor
resolution: foldsIntoEndpoint refuses the combination. Tested.
status: addressed
---
