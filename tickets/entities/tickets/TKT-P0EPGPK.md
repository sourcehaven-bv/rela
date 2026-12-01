---
id: TKT-P0EPGPK
type: ticket
title: Sanitise webhook markdown on the server
kind: enhancement
priority: high
effort: s
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

## Description

Webhook values are inserted into markdown bodies unescaped (`ValueRaw`, and
since #106 `markdown:` fields). Any principal that can reach `/hooks/*` can
store images (tracking pixels), raw HTML and links with arbitrary schemes. The
frontend's DOMPurify stops scripts but not links or images.

Sanitise webhook values on the server before they become markdown: round-trip
them through `htmlmd` (markdown to sanitised HTML and back), which drops images,
raw HTML and links whose scheme is not http, https or mailto.

## Threat model

- Asset: entity bodies read by other users; reader privacy (no remote fetch on view).
- Actor: any service account or caller authorised for a `/hooks/*` route, or a compromised producer.
- Threats: tracking pixel via `![](https://evil/p.gif)`; phishing via `[x](javascript:...)` or `data:` links; raw HTML smuggled past a future renderer change; heading forgery (already handled by flattening and #106 validation).
- Controls: server-side sanitiser on every webhook value that reaches a markdown body (`ValueRaw` and `markdown:`), fail closed by escaping when the sanitiser errors (oversize input, no fixed point). Properties are unchanged: they are not markdown.
- Residual: http(s) links remain (a producer may send links on purpose); bare URLs still autolink.

## Decision on ValueRaw

Sanitise plain `ValueRaw` values too. The threat is the same caller, and http(s)
links, emphasis and code survive, so producers that send markdown on purpose
keep working.
