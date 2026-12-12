---
id: RR-U8HI7HN
type: review-response
title: Expanded spec key equals an explicit typed spec
finding: An expanded per-type spec has the same Key as an explicit related(... {type='A'}). Answer should reuse a computed per-type answer.
severity: nit
resolution: relresolve.Answer answers per-type specs through the same per-key cache as explicit specs.
status: addressed
---

## Finding

An expanded per-type spec has the same Key as the author's own related(...,
{type='A'}). Answer should reuse an already computed per-type answer instead of
querying twice.
