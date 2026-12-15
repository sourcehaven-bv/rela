---
id: RR-V2IEF82
type: review-response
title: Boot refusal after a recorded shape change has no postgres test
finding: The four tests in realtime_localchannels_test.go never ran on postgres; a pgstore version would cover it.
severity: nit
resolution: TKT-QH5AT9F adds TestRealtime_BootRefusesShapeRecordedInBackend, which runs on postgres.
reason: New coverage, outside this ticket, which converts existing tests.
status: addressed
---
