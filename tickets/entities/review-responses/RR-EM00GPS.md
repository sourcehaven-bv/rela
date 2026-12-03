---
id: RR-EM00GPS
type: review-response
title: Retained bodies multiply memory
finding: Up to 16 delta subs per stream retain parsed bodies until drain; anonymous callers have no per-identity cap.
severity: minor
reason: Authenticated callers are capped at 64 subscriptions across streams (liveMaxPerIdentity); rows are shared per pair and dropped at drain. A hub-wide byte budget fits better with the round scoping in TKT-DCTN93X.
status: deferred
---
