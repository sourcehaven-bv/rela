---
id: TKT-M23KEJ2
type: ticket
title: Split the filesystem store into read views, a writer and a watcher
kind: chore
priority: medium
effort: m
completed: "2026-12-24"
status: done
---

## Description
Part of TKT-N0IKN9. `fsstore.FSStore` declares 95 methods, 40 of them exported.
Move its index and lock to a shared `state`, and its reads, writes, attachment
files, startup scan, schema reload and external watcher to their own types.
Locking, events and file formats stay the same, and the plimsoll exceptions go
away.

The view a Tx callback receives no longer offers `FormatEntity`,
`FormatRelation`, `SetSchemas`, `StartWatching` and `StopWatching`. No caller
uses them there. A formatting rewrite or a schema reload through the view
deadlocked.
