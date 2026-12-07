---
id: RR-DN9SZLZ
type: review-response
title: Git-crypt test never showed the watcher saw the lock
finding: GET reads the file per request, so the lock half passed without the watcher.
severity: significant
resolution: The test waits until search drops TSK-001 after the lock and asserts old values are not served; fails with the watcher disabled.
status: addressed
---
