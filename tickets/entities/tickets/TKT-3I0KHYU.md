---
id: TKT-3I0KHYU
type: ticket
title: Give every attachment upload its own object key
kind: enhancement
priority: medium
effort: m
started: "2026-12-09"
completed: "2026-12-09"
status: done
---

## Description

Object garbage collection deletes under per-object advisory locks, but a delete
can still land after the collector released its locks:

- a DeleteObjects request that times out may still be carried out by S3;
- the collector session is killed or its connection drops during the request.

Today the object key is the content hash alone, so a writer that stores the same
bytes reuses that key, commits its row, and can then lose the object to the late
delete (RR-RQBXNH1 in TKT-VCE30IJ).

Fix: give every upload its own key, `<scope>/<schema>/sha256/<hash>.<gen>`,
where `gen` is 128 random bits in hex, and store `gen` on the row
(`attachments.object_gen`). A key is written once and never written again.

- A writer never reuses a key. It commits a reservation for its new key in
`attachment_object_reservations`, uploads with no transaction open, then deletes
the reservation and writes the row in one transaction. A write inside `Store.Tx`
uploads under the shared object lock instead.
- The collector judges each key on its own: a key is garbage when no row and
no reservation names that hash and `gen`.
- A late delete therefore removes only a dead key.

Rows from before this change keep `object_gen` NULL and the legacy key.

Detecting rows whose object is missing for other reasons (manual deletes,
lifecycle rules) is split off into its own ticket.

## Acceptance criteria

- New uploads use a per-upload key; the row records `object_gen`.
- A writer never uploads to a key that already existed.
- Garbage collection deletes an unreferenced `gen` key while a row still
names another key with the same hash.
- Legacy rows and objects keep working; an old binary's collector leaves
the new keys alone.
- A test shows a delete that lands late does not remove a committed row's
object.
