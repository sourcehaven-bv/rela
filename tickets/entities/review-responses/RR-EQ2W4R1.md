---
id: RR-EQ2W4R1
type: review-response
title: 'Design: process-global state after the move'
finding: 'Logging, command confinement, signal handlers and pprof stay process-wide once main becomes a library function.'
severity: significant
resolution: 'Package doc states Main configures process-wide state and runs once per process; signal.Stop on return; pprof stays on a private mux.'
status: addressed
---
