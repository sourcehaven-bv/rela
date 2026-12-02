---
id: RR-I87R82O
type: review-response
title: 'Design: sqlite document actions not covered'
finding: document_sqlite.go and database_sqlite.go use appbuild helpers, fsimport and storage.FS.
severity: critical
resolution: Added pkg/relaapp/document with DTO Report; each action takes the lock on a closed project.
status: addressed
---
