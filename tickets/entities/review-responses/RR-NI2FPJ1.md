---
id: RR-NI2FPJ1
type: review-response
title: resolveDynamic runs twice on a join
finding: collectionJoin and attachToDriver each resolve the driver.
severity: nit
reason: Both are gated reads in one request; a driver that disappears between them makes attachToDriver fail closed. Passing the resolved collection would change attachToDriver's signature for its create caller too.
status: wont-fix
---
