---
id: RR-L4PEUCA
type: review-response
title: Quiet fallback under repeated failure
finding: A delta sub gets no refetch when rounds overflow or replays keep failing.
severity: minor
resolution: Recorded in the fallback doc. A notify sub gets no frame on a failed replay either; overflow rotates so the replay runs within ceil(n/cap) ticks.
status: addressed
---
