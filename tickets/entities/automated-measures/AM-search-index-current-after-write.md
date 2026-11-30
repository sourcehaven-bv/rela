---
id: AM-search-index-current-after-write
type: automated-measure
title: Startup after a write does not rebuild the search index
description: Test that a startup following an in-process write finds the search index current and skips the backfill.
kind: test
location: internal/appbuild/bleveindex_shared_test.go
status: proposed
---
