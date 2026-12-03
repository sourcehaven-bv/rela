---
id: RR-X4AIH7U
type: review-response
title: Purge cascade recorded relation versions with RecordID 0
finding: recordPurge versioned purged relations after the rows were gone.
severity: significant
resolution: PurgeExpired reads lineage before each purge and passes it to recordPurge.
status: addressed
---
