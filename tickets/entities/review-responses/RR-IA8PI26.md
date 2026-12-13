---
id: RR-IA8PI26
type: review-response
title: Op seq reused after purge
finding: ApplyAppend numbered from len(ops) so a purge let a new op reuse a seq
severity: significant
resolution: Changeset.SeqFloor records the highest purged seq; append numbers after max(seq, floor); conformance test AppendAfterPurgeNewSeqs
status: addressed
---
