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

Also document that a proposer who may no longer read an entity can conclude that it was deleted from a refused withdrawal, or from a changeset that disappears after 7 days instead of 30.
