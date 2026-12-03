---
id: RR-K26YM1Y
type: review-response
title: 'Design: quiet fallback starvation'
finding: A delta sub in fallback gets no signal until replayed.
severity: minor
resolution: run() replays pending subs on every tick (hasPending); a test pins the replay on the next tick.
status: addressed
---
