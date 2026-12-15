---
id: RR-2JBHOI4
type: review-response
title: Guard misses packages that the tag changes indirectly
finding: The guard found a package only by its own build constraint or a backendtest import. pkg/reladocs and pkg/localbackend fail on the postgres build and were not reported.
severity: significant
resolution: The guard also takes every package whose tests link internal/appbuild. The reladocs test is fixed. Desktop-only packages are listed with the reason.
status: addressed
---
