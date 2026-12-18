---
id: TKT-95XCNUY
type: ticket
title: Judge relation rules with template defaults in the web API and for row references
kind: enhancement
priority: medium
effort: s
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

The `relations:` rules judge a new source row. Since TKT-ZNS7V8 a linked create
and a batch create judge it with its template defaults. Two paths still judge
only the values in the request:

- a create with relations in the data-entry API (`internal/httpapi/write_handler.go`);
- a reference in a `rows` property of a new entity (`checkRowRefs` in `internal/entitymanager`).

A rule that refuses only because of a template default does not stop the edge
there. Judge the same row on every path.

A value that a before-save hook sets is not judged in a linked or batch create
either. Decide whether it must be.

The web API also judges the new row without its computed properties.
