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
- Availability: goldmark's link parsing is quadratic (a 32 KiB run of `[` took about 1.2 s), and GFM tables pad every row to the header width (30 KiB of wide-header tables produced 2.9 MB in 4.1 s). A request timeout does not stop either. The sanitiser converts blocks split at blank lines and escapes a body over 32 KiB, and a block over 4 KiB, every block after the first 512, one that would take the body over 4096 estimated table cells (issue #140: the limit was per block, so about 90 small tables took 2.75 s; about 10,900 one-line blocks took 0.25 s), or whose output is more than twice its size. Measured worst case across the probed patterns (link brackets, images, quotes, emphasis, lists, tables, entities) is about 0.2 s per delivery, with output at most twice the input. TestSanitizeMarkdown_HostileInputIsBounded and TestSanitizeMarkdown_WideTablesAreBounded pin it.
- Residual: http(s) links remain (a producer may send links on purpose); bare URLs still autolink.

## Decision on ValueRaw

Sanitise plain `ValueRaw` values too. The threat is the same caller, and http(s)
links, emphasis and code survive, so producers that send markdown on purpose
keep working.
