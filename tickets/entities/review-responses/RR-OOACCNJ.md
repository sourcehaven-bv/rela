---
id: RR-OOACCNJ
type: review-response
title: Test gaps for checksum, age filter and failed delete
finding: Put's signed hash, an inclusive age filter and a failing DeleteMany were untested.
severity: minor
resolution: TestPutSignsTheSHA256OfTheBytes records the header through a proxy (fails with an unsigned payload); a future before returns every key; TestCollectGarbageFailedDeleteKeepsWritersSafe covers a partial delete failure.
status: addressed
---
