---
id: RR-TPXNN7O
type: review-response
title: archguard skipped rela-server without asserting
finding: uiconfiglink_test.go skipped cmd/rela-server and asserted nothing about it.
severity: minor
resolution: Added TestServerLinksNoUI over the default, postgres and sqlite builds.
status: addressed
---
