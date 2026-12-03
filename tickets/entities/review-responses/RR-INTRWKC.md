---
id: RR-INTRWKC
type: review-response
title: 'Setup state lifecycle'
finding: 'WriteSetup on a project in setup state held the lock and left a stale object.'
severity: significant
resolution: 'Design: WriteSetup writes through the held handle, then the object is spent (later calls return ErrClosed); the caller reopens. Start, Notices and Handler return ErrNeedsSetup in setup state.'
status: addressed
---
