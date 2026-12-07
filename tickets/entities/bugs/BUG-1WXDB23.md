---
id: BUG-1WXDB23
type: bug
title: 'Live hub: an empty user is not the anonymous identity'
description: The live hub treats only unknown as the anonymous identity; a resolver that stamps an empty user gets per-identity caps and joins presence as an empty user.
priority: low
status: backlog
---

## Description

The live hub treats only `principal.Unknown` as the shared anonymous identity
(`liveHub.replace`, presence), while `isUnnamedStamp` treats both `""` and
`unknown` as unnamed. A resolver that stamps an empty user (an embedder calling
`SetPrincipalResolver` with `HeaderPrincipalResolver` directly) gets
per-identity caps and joins presence as user `""`, on `_events` and on
`Host.Watch` alike. Latent: every production resolver chain ends in the default
resolver, which stamps `unknown`.

Fix: a `principal.IsAnonymous` helper used by `replace`, `applyPresenceLocked`
and `isUnnamedStamp`, or normalize `""` to `unknown` in `stampAuditPrincipal`.
Found in review of TKT-PEYOV7K (RR-OYWNK3R).
