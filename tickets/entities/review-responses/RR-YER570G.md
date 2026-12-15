---
id: RR-YER570G
type: review-response
title: Recording the results needs the transaction's connection
finding: The Postgres changeset store opens its own transaction, so the results and the writes could disagree.
severity: significant
resolution: The Record contract says that it writes through the view. The requirement is on TKT-45J3MAF.
status: addressed
---
