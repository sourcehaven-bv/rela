---
id: AM-cascade-delete-relation-history
type: automated-measure
title: 'Regression test: cascade delete records relation history on sqlite'
description: Deletes an entity with an unversioned outgoing relation through Lua and asserts the relation history ends in a delete with no record_failed log.
kind: test
location: internal/appbuild/cascadereldelete_sqlite_test.go (TestSQLiteCascadeDeleteRecordsRelationHistory)
status: active
---
