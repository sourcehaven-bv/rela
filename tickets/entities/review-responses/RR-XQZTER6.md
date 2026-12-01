---
id: RR-XQZTER6
type: review-response
title: 'LocalProject owns worker lifecycle'
finding: 'Close had no defined teardown order; Start returned a done channel and Notices ran on the caller ctx.'
severity: significant
resolution: 'Design: LocalProject holds an internal cancel ctx; Start/Stop/Notices derive from it; Close cancels, waits for every goroutine, then closes services; Close is idempotent and later calls return ErrClosed.'
status: addressed
---
