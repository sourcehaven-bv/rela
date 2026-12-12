---
id: TKT-263EZCV
type: ticket
title: Field restrictions on a face should also protect the body text
kind: enhancement
priority: high
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
description: 'A role limited by a fields: block to some fields on a face can still rewrite the entity body text. The body should be covered by the same restriction unless the role is explicitly allowed to change it.'
---

## Problem

A role can be allowed to change only certain fields on a face, for example only
the signed PDF on the published version of a document. The rest of that face
should stay read-only. Today the body text of the entity is not covered by that
restriction. A role that may change one field can also rewrite the body text of
the published version.

## Desired behaviour

When a role may change only some fields on a face, it cannot change the body
text of that face, unless the role is explicitly allowed to.

## Use case

After a document is adopted, the CISO and management may add the signed PDF to
the adopted version. They must not be able to change the adopted text itself.
That text may only change by adopting a new version.
