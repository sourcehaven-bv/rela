---
id: TKT-QH5AT9F
type: ticket
title: Test the recorded channel shape check on postgres
kind: test
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

Follow-up of TKT-IXYJ6MB (RR-V2IEF82). A build refuses a `realtime.yaml` that
changes the shape of a channel type the channel store has recorded. The tests
for that refusal assemble over in-memory stores and only run where channels live
in the project directory, so postgres, where channels live in the database, had
no test.

`TestRealtime_BootRefusesShapeRecordedInBackend` records a channel type through
one build and expects a second build over the same backend to refuse the changed
cardinality. It runs on every build except memorybackend, where each build
starts with an empty store.

## Acceptance criteria

1. The test passes with `-tags postgres` and `RELA_TEST_DATABASE_REQUIRED=1`,
with `-tags sqlite`, and on the default build.
