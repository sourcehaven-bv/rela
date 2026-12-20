---
id: RR-KVD7NBE
type: review-response
title: _printregs bypasses the print gate
finding: gopher-lua base lib exposes _printregs, which writes registers (entity values) to stderr.
severity: significant
resolution: Removed _printregs, setfenv and getfenv from the migration sandbox.
status: addressed
---
