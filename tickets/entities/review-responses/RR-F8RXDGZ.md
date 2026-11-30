---
id: RR-F8RXDGZ
type: review-response
title: Concurrent appends create multi-row cells
finding: Append had no concurrency check, so two users filling an empty cell both appended.
severity: significant
resolution: Before an append the grid re-reads the cell; a filled cell shows the other value instead of appending. Test added. A narrow race remains between the re-read and the append.
status: addressed
---
