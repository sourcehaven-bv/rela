---
id: TKT-Q1293TX
type: ticket
title: Split realtime.Service and MessageView into parts
kind: chore
priority: medium
effort: m
completed: "2026-12-24"
status: done
---

## Description

`realtime.Service` was above the plimsoll method limits and
`realtime.MessageView` above the field limit. Both carried directives. Part of
TKT-N0IKN9.

- `Service`: opening an operation, and reading and rendering messages, moves to
`opener`. Posting, editing and deleting messages moves to `messageWriter`, and
message actions to `actionRunner`. All parts share one `opener`.
- `MessageView`: it embeds `channels.Thread` in place of its four thread fields.
The JSON is unchanged, and `TestMessageView_WireShape` pins its keys and their
order.

The directives are gone.
