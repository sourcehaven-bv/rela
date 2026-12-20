---
id: BUG-KABQT1
type: bug
title: Unguarded copies write mapped fields without the field write check
description: An unguarded copy is authorized by the row grant on the target only; its field mappings then write target properties with no field-grant check, so a mapped read-only field can be set by editing the source and invoking the copy.
priority: medium
why1: The copy engine authorized an unguarded copy with the row grant on its target and then wrote every mapped field without asking the field write gate.
why2: 'The field gate runs only on a FieldGated manager handle or in the data-entry handlers, and the HTTP copy surface had neither: it got the default handle and its handler checks no fields.'
why3: The default handle skips the gate because its callers are expected to check fields themselves, and nothing records which surfaces actually do.
why4: Copies were added after the field gate, and their review compared them with row grants and guards, not with the field-level rules of PATCH and create.
why5: 'There is no test that every data-entry write surface refuses a field outside the caller''s fields: grant.'
prevention: 'The copy engine asks the field gate itself on a field-gated handle and again inside the transaction; the HTTP surface gets that handle; TestCopy_MappedFieldsPassTheFieldGate pins the 403. A copy gates its whole declared mapping on purpose: the caller picks the source.'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

Found in the TKT-0XL8MF security review (copy.go buildCopyTarget,
authorizeCopy). Pre-existing.
