---
id: BUG-XU5O0WO
type: bug
title: Case-only rename deletes the entity file on a case-insensitive disk
description: On macOS or Windows, RenameFamily(REQ-a, REQ-A) in fsstore returns no error but deletes the entity's markdown file and its relation files.
priority: high
effort: s
why1: renameEntity and rewriteRelationFiles write each file under the new name and then remove the old name. When the names differ only in case, a case-insensitive disk sees one file, so the remove deletes the file just written.
why2: The write-then-remove order was chosen for crash safety (the old copy stays until the new one exists), assuming two names are two files. Case-only renames were allowed later (BUG-3RCWNS) without revisiting that assumption.
why3: Every fsstore test runs on MemFS or a Linux directory, which distinguish case. The conformance case RenameToOwnCaseVariantIsAllowed only checks the in-memory index, which fsstore updates correctly, so the lost file never showed.
why4: There was no test double for a case-insensitive disk, so no test could reproduce how macOS and Windows behave, even though most local fsstore users run on them.
why5: Disk semantics that differ per OS (case folding) were not part of the store contract tests; a file path rule was verified only on the disk of the CI runner.
prevention: storagetest.CaseInsensitiveFS copies the APFS rules, and TestConformance_CaseInsensitiveDisk runs the whole store conformance suite on it, so any write path that loses a file under a case variant fails on Linux CI. RenameToOwnCaseVariantKeepsContent checks the content and relations after a case-only rename on every backend.
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Reproduction

On macOS (APFS, case-insensitive by default), create `REQ-a` in an fsstore
project and call `RenameFamily(ctx, "REQ-a", "REQ-A")`. The call returns no
error, but `entities/requirements/` is empty afterwards. The entity is gone from
disk and does not come back on reopen. MemFS does not show the bug, because it
distinguishes case.

## Root cause

`renameEntity` writes each state file under the new name, then removes the old
name. When the two names differ only in case, a case-insensitive disk sees one
file, so the remove deletes the file just written. Relation files that carry the
id in their name follow the same write-then-remove pattern.

Renaming an id to itself had the same flaw on every disk: the old and new key
are equal, so the remove deleted the file just written.

## Fix

`rewriteAs` decides per file. Equal keys: write only. Keys that differ only in
case: rename the file to the new spelling first, then rewrite it in place, and
never remove the old name. Other keys: write the new file, then remove the old
one, as before. The rename works on both kinds of disk, and the file is never
missing. A crash between the rename and the rewrite leaves a file whose name has
the new id; the open scan takes the id from the file name, so the entity loads
under the new id. If the rewrite fails, the file is renamed back.

The file watcher also needed a fix. After a case-only rename the disk still
opens the old name, so the event for it re-indexed the old relation, and a
delete of that ghost would remove the real file. The watcher now ignores an
event for a name that the index holds only under another case and that the
directory does not list.

## Related areas checked

- Content states (faces): fixed with the same helper, per state file.
- Relation files that carry the id in their name: fixed with the same helper.
- Attachment folders: already moved with one `Rename`, which changes the case
on APFS and NTFS. Covered by the new test.
- `ConvertEntity` / `ReplaceEntityFamily`: the target is another type
directory, and type directories are unique under case folding, so the source
remove never hits the target. Covered by a test on both disks.
- Recovery of a partial rename at start: fsstore has none. A crash leaves at
most both copies (other renames) or one renamed copy (case-only renames).
