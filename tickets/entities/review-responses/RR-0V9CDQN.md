---
id: RR-0V9CDQN
type: review-response
title: 'UI test files import rela internals'
finding: 'dataentry tests import acl, project, rootfs, metamodel.'
severity: significant
reason: 'Phase 6 work: the tests move or change with the module split. The guard lists the exempt test files explicitly, so the list can only shrink and no new test file can add such an import.'
status: deferred
---
