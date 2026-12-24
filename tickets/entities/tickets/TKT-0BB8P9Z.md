---
id: TKT-0BB8P9Z
type: ticket
title: Group rarely set keys of EntityDef and PropertyDef in inline structs
kind: refactor
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

`EntityDef` (21 exported fields) and `PropertyDef` (23) in
`internal/metamodel/types.go` were held by plimsoll directives (TKT-N0IKN9).

Keys that belong together move into structs embedded with `yaml:",inline"`:
`TypeDocs`, `TypeColors` and `TypeInheritance` for an entity type, `FileOptions`
and `ExternalRefOptions` for a property. The format of schema.yaml, the encoded
output, the schema hashes and the error texts stay the same.
