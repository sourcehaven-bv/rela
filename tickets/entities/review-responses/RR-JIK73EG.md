---
id: RR-JIK73EG
type: review-response
title: The old config file name was not refused by the real loaders
finding: Only FSLoader and configsql checked for data-entry.yaml. rela-server gave no hint, rela validate reported the project as valid, the desktop offered to set it up anew and db load dropped the file.
severity: critical
resolution: 'rootfs.Dir refuses it, and so do validate, migrate, db load, db reconcile and analyze schema. Tests: TestDirRefusesRenamedFile, TestRenamedConfigIsRefused, TestSQLite_CollectRefusesRenamedConfig.'
status: addressed
---
