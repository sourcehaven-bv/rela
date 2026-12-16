---
id: RR-K2FLIU8
type: review-response
title: Watcher re-indexes the old spelling after a case-only rename
finding: After a case-only rename, the watcher event for the old name reads the renamed file through the case-insensitive disk and re-adds the old relation; deleting that ghost would remove the real file.
severity: critical
resolution: staleCaseAlias in watcher.go ignores an event for a name the index holds only under another case and that the directory does not list. TestWatcher_CaseOnlyRename_IgnoresOldSpelling fails without it.
status: addressed
---
