---
id: RR-D84ILRE
type: review-response
title: Unbounded read after the windows not reached on SQL backends
finding: The offset-only read after the last window ran only on memstore.
severity: minor
resolution: New case 'sparse match reaches the unbounded read' runs on all three backends.
status: addressed
---
