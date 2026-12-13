---
id: TKT-IASYDD4
type: ticket
title: ACL grant related() refuses faced rows
kind: enhancement
priority: medium
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

An ACL grant `when:` with `related(...)` cannot answer an entity on a named
face: `affordances.traversalFor` refuses faced rows and the grant does not
apply. BUG-8KDJRFP lifted the same refusal for validation rules, because a
condition follows identity-scoped relations only and every face of an id has the
same answer.

Check whether the same argument holds for ACL grants, including the row gate and
search scope, and lift the refusal if it does.

## Acceptance

- A grant `when: related(...)` applies to a faced row the same way as to a
faceless one, or the guide says why it cannot.
- Tests on memstore and pgstore.
