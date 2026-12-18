---
id: TKT-5YB6FEN
type: ticket
title: Document proposal mode
kind: docs
priority: medium
effort: s
status: backlog
---

## Description

A guide for proposal mode (configuring the write mode, reviewing changesets) in
docs-project, and a section in the ACL security guide on why proposal mode is
the defence against AI writers and what it does not cover.

Name the risks that remain: a script with `http` can call rela's public address,
and a token without a listed `principal_type` writes live.

Also document that an id or a text of a purged entity inside a value of another proposed change, or in the note of a changeset, is not erased.

Also document that a rename to an id of another length changes the size that counts for the limits of a changeset.
