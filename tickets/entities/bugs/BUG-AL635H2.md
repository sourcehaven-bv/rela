---
id: BUG-AL635H2
type: bug
title: Document render cache files are never removed
description: 'Command-render cache files (HTML and Markdown) in state.KV are never removed: not when superseded, not on entity delete or purge.'
priority: medium
status: backlog
---

## Description

The command-render document cache in `state.KV`
(`documents/<entry>-<document>-<hash>.html` and its `.md` companion) has no
retention: a file written for an older content hash is never removed, and
nothing removes an entry's files when the entity is deleted or its history
purged. The files grow with every content change of an entry that has a
`command:` document.

Fix: delete the superseded pair when a new hash is written (the previous hash is
known at render time), remove an entry's files on entity delete and purge, and
give the directory a retention period. Found in the PR guidance check of
TKT-TQ0JXZR.
