---
id: TKT-V5OBPSH
type: ticket
title: Split the in-memory store into read views and a writer
kind: chore
priority: medium
effort: m
completed: "2026-12-24"
status: done
---

## Description
Part of TKT-N0IKN9. `memstore.MemStore` declares 55 methods, 37 of them
exported. Move its data and lock to a shared `state`, its reads to views over
that state, and its writes to a `writer` that both the store and its Tx view
use. Locking, events and the method sets stay the same, and the plimsoll
exceptions go away.
