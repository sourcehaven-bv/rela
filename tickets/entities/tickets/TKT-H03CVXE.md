---
id: TKT-H03CVXE
type: ticket
title: Research a before-save hook that may change or refuse a write
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

Research whether rela needs a before-save hook: code that runs on a write and
may change the incoming values (normalise a field, compute a slug) or refuse the
write with a message, like PocketBase onRecordCreate. Research only; no
implementation until the user decides.
