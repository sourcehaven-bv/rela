---
id: TKT-EQ25XCT
type: ticket
title: A create form can start a relation at the signed-in user
kind: enhancement
priority: medium
effort: s
started: "2026-12-24"
status: done
completed: "2026-12-24"
---

## Description

The rela part of TKT-LT8Q3M6 (GitHub #520) that the web UI builds on.

A relation field of a form takes `default:`, an entity id or `$user`. The API
serves only that the field has a default. `GET /api/v1/_assign?form=` answers
the values for the caller, because they need the caller's identity and read
rights. The quick entry type on the wire gets a list of
targets, which rela-deck fills.

## Acceptance

- A default the caller cannot use is left out, and a missing, a hidden and a
wrong-type entity give the same answer.
- The config refuses a default on an incoming relation, two defaults for one
relation, `target`, and an id with a face.
