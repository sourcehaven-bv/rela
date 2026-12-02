---
id: BUG-1QQS6G5
type: bug
title: Cascade entity delete fails to record relation delete versions
description: A cascade delete logs relation_version.record_failed per relation and the relation history misses its delete when no sweep has versioned the relation yet.
priority: medium
effort: s
why1: DeleteEntity writes the cascaded relations' delete versions after commit with RecordID 0, so the store must resolve the lineage from the key after the row is gone.
why2: The dead-row fallback only finds a lineage that already has a version row; create versions come from the sweep, so a relation created since the last tick has none.
why3: ReplaceRelations and the conversion flow read lineage ids before their Tx (RelationLineageReader), but the entity, face and owned-entity deletes were not moved to that pattern.
why4: The lineage reader was added for one caller; the other post-commit captures that pass RecordID 0 were not audited.
why5: No test deletes an unversioned relation through a cascade on a database backend; the existing cascade tests ran on stores or timings where a version row already existed.
prevention: TestSQLiteCascadeDeleteRecordsRelationHistory deletes an unversioned relation through a Lua cascade with no sweep and asserts a delete version and no record_failed log.
started: "2026-12-02"
completed: "2026-12-02"
status: done
---

## Reproduction

On the sqlite build, with no version sweep tick between create and delete:

1. Create A and B, and the relation A→B.
2. Run `rela.delete_entity(A, true)` from a Lua script.

The entity and the relation are deleted. rela logs one error per cascaded
relation:

```
level=ERROR msg=relation_version.record_failed op=delete ... error="sqlitestore: resolve rel_record_id for A--rel--B: store: not found"
```

The relation's history has no delete version.

## Cause

DeleteEntity writes the cascade's relation versions after the transaction
commits, with RecordID 0. The store then resolves the lineage id from the key.
The live row is gone, and the fallback finds a lineage only if the sweep already
wrote a version for the relation.

## Fix

Read the lineage ids of the incident relations inside the delete transaction,
before the store delete, and pass them to the version capture.
