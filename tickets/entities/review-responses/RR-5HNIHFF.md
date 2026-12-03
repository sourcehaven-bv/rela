---
id: RR-5HNIHFF
type: review-response
title: 1 MiB cap makes a full board fall back to live:changed
finding: 1000 full rows can pass liveDeltaMaxBody.
severity: significant
resolution: 'Documented: ask for fewer fields or a smaller per_group to keep delta frames. The fallback and recovery are pinned by TestLiveDelta_UndiffableFallsBackThenResets and TestBodyCaptureCap.'
status: addressed
---
