---
id: RR-18CZ3L7
type: review-response
title: openCustomEntry godoc names the wrong test and a rela-internal link
finding: The godoc named a test that does not exist and linked [rootfs.Dir], which the UI module cannot resolve after the move.
severity: minor
resolution: The godoc now names rela's TestDir_NestedRootRefusesSymlinks in plain text.
status: addressed
---
