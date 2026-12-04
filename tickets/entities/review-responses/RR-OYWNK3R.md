---
id: RR-OYWNK3R
type: review-response
title: Empty user is not treated as the anonymous identity
finding: liveHub.replace and presence treat only principal.Unknown as anonymous; an embedder resolver that stamps an empty user gets per-identity caps and joins presence as an empty user.
severity: minor
reason: 'Latent: every production resolver chain ends in the default resolver that stamps unknown. _events has the same gap; fixing it touches presence and isUnnamedStamp and belongs in its own change (BUG-1WXDB23). Watch used to refuse an empty user and now treats it as its own named identity, as _events does.'
status: deferred
---
