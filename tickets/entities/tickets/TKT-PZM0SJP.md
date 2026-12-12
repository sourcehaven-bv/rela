---
id: TKT-PZM0SJP
type: ticket
title: 'Client ceiling: relation_writes axis for relation-grant edges'
kind: enhancement
priority: medium
effort: s
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

A client baseline cannot let an agent write an edge without also letting it
create or update the edge's source entity type. The ceiling checks the verb on
the relation's source type before `relation_grants:` is considered, and
`client_baselines` has no per-relation key.

Example: an agent may create tasks only. Assigning a person to a task (`person
--responsible_for--> task`) is refused, because the ceiling does not allow
create on `person`. The only workaround is to allow create on `person`, which
lets the agent create person records and write every other edge from a person
that its user may write.

## Design

Add an allowlist axis `relation_writes: [<relation type>]` to `client_baselines`
and `scope_grants`.

- A relation write passes the ceiling when its relation type is listed, or when
the ceiling allows the verb on the source type (today's rule).
- The axis only names types that have a `relation_grants:` entry. A listed edge
is still authorized only through that grant: the source-type grant path
re-applies the source-type ceiling. The ceiling never grants.
- Role-conferring relations (`role_relations`, the membership relation) are a
load error. No wildcard, no face, no deny form.
- An omitted axis changes nothing, so no existing baseline widens on upgrade.
- It compiles to an allowlist at load; the evaluator gets no deny primitive.

## Acceptance criteria

- An agent under a baseline without create on `person` can create the
assignment edge when its user holds the relation grant's permission.
- The same agent still cannot create a `person`, cannot write an unlisted edge
from a person, and cannot write a role-conferring edge.
- Load errors for: an entry without a `relation_grants` entry, a role-conferring
type, `*`, a face, a blank entry.
- Docs describe the key in the client-attenuation section.
