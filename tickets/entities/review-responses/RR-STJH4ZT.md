---
id: RR-STJH4ZT
type: review-response
title: A daily ticker rarely fires after restarts
finding: The reused ticker pattern first fires after one interval; daily restarts and the CLI never run it; runs are capped at 15 minutes.
severity: significant
resolution: Hourly ticker plus enqueue at boot; last-run marker in state.KV; re-enqueue when a batch is full; stop before the cap.
status: addressed
---
