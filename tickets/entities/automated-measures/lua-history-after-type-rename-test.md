---
id: lua-history-after-type-rename-test
type: automated-measure
title: Lua reads full history after a type-rename migration
description: Sqlite end-to-end test that creates an entity, runs a rename_entity_type data migration, and reads every version from a scheduled Lua script under an ACL policy. Fails if a version written under the old type name stops being served or loses its current_schema marker.
kind: test
location: internal/appbuild/luahistory_rename_sqlite_test.go
status: active
---

## Purpose

Close the gap that let BUG-TJ6DFCO ship: type-rename migrations and content
versioning were never tested together, so no test read history across a rename.
