---
id: TKT-JVA3ZTC
type: ticket
title: Split ScriptReader and UnrestrictedReader into an address reader and their own reads
kind: refactor
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

`visibility.ScriptReader` and `visibility.UnrestrictedReader` carried
`//plimsoll:max-exported-methods` directives. Both answered address, family and
header lookups with the same code over a `Resolver`. Part of TKT-N0IKN9.

- `addressReader` holds the resolver, the world and the identity binder, and
the lookups that need only those. Both readers embed it.

The gate and the redaction stay in the `Resolver`, so each read is gated and
redacted once, as before. The method sets of both readers are unchanged and the
directives are gone.
