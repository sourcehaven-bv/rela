---
id: RR-WRE6G7T
type: review-response
title: hdiutil create prints a deprecation warning
finding: macOS 27 warns that hdiutil create -volname -format is deprecated in favour of diskutil image create.
severity: minor
reason: Only a warning today; the switch to diskutil image create is a separate change with its own runner test.
status: deferred
---
