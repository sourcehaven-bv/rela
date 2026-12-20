---
id: GUIDE-acl-overview
type: guide
title: "ACL: Authorization Overview"
status: published
order: 20
audience: intermediate
summary: "How rela's role-based authorization works end-to-end: from acl.yaml + the graph to a write decision and its audit attribution"
---

This guide walks through rela's authorization system end-to-end: how
an `acl.yaml` policy plus the graph's `member-of` and
`inherit_roles_through` edges become a per-write Allow/Deny decision
with full role-attribution provenance. Read [CON-authorization]
first for the vocabulary.

## How it fits together

The ACL system is one moving part: a `*acl.Declarative` constructed
from the policy plus a store-backed graph. Every write call moves
through it.

```mermaid
graph TD
    subgraph Inputs
        Policy[acl.yaml<br/>roles · assignments<br/>role_relations<br/>inherit_roles_through]
        Graph[(Store-backed Graph<br/>member-of edges<br/>role-relation edges<br/>containment edges)]
    end

    subgraph Boot
        Declarative["*acl.Declarative<br/>(policy + graph)"]
    end

    Policy -->|NewDeclarative| Declarative
    Graph -->|aclstore.NewGraph| Declarative

    subgraph PerRequest [Per HTTP request]
        Middleware[attachACLRequest middleware]
        Identity["acl.Identity<br/>(principal + member-of closure)"]
        Request["*acl.Request<br/>(per-call scope<br/>roles from the Identity)"]
        Resolver{Resolver}
    end

    Middleware -->|IdentityResolver.Resolve p| Identity
    Identity -->|d.ForIdentity| Request
    Declarative -.references.-> Middleware

    subgraph WriteCall [Per write call]
        WReq[WriteRequest<br/>Op + Subject]
        Decision[Decision<br/>Allow · RuleKind · RuleID<br/>Reason · Attributions]
        Audit[(Audit log<br/>denied-write rows)]
    end

    Request -->|AuthorizeWrite| Resolver
    WReq --> Resolver
    Resolver -->|two-layer walk:<br/>member-of × ancestors| Decision
    Decision -->|on deny:<br/>Attributions| Audit

    style Declarative fill:#e1f5ff
    style Request fill:#fff4e1
    style Decision fill:#e8f5e9
    style Audit fill:#fce4ec
```

## Write sequence

A single PATCH from the SPA to the data-entry server traces through
the stack like this:

```mermaid
sequenceDiagram
    participant SPA as SPA / browser
    participant Router as httpapi router
    participant Mid as attachACLRequest
    participant EM as entitymanager.Manager
    participant D as Declarative.AuthorizeWrite
    participant Res as Resolver
    participant Graph as StoreGraph
    participant Aud as Audit log

    SPA->>Router: PATCH /api/v1/tickets/TKT-001
    Router->>Mid: handler chain
    Mid->>Graph: IdentityResolver.Resolve(principal.From(ctx))<br/>OutgoingRelations(user, "member-of"), once
    Graph-->>Mid: members closure (acl.Identity)
    Mid->>D: d.ForIdentity(identity)
    D-->>Mid: *Request (global roles computed, no graph read)
    Mid->>Router: ctx = acl.WithRequest(ctx, req)
    Router->>EM: UpdateEntity(ctx, e, opts)
    EM->>D: AuthorizeWrite({Op: Update, Subject: EntitySubject{TKT-001}})

    rect rgb(240, 248, 255)
        note right of D: Per-request scope.<br/>The member-of walk already ran at the edge.
        D->>Res: Request.ForEntity(ctx, "ticket", "TKT-001")
        Res->>Graph: OutgoingRelations(entity, inherit_roles_through)
        Graph-->>Res: ancestor chain
        Res->>Graph: HasEdge(member, rel-type, target)<br/>for each (member, target) ∈ members × chain
        Graph-->>Res: hit / miss per probe
        Res-->>D: []RoleAttribution
    end

    D-->>EM: Decision{Allow=false, RuleKind="role-grant",<br/>RuleID="triager", Reason="...", Attributions=[...]}
    EM->>Aud: denied-write row<br/>(Subject.ID, full Attributions)
    EM-->>Router: *ForbiddenError
    Router-->>SPA: 403 problem+json {detail, rule_kind, rule_id}<br/>(attribution omitted)
```

The single `Request` is what makes the per-list response viable: a
list of 50 tickets reuses one member-of walk and one ancestor chain
per ticket, instead of re-walking 50× from scratch.

Identity resolution is an explicit step at the request edge. Each
transport (data-entry, MCP, the scheduler, the CLI, Lua) resolves the
principal once with `IdentityResolver`, calls `Declarative.ForIdentity`,
and attaches the `Request` with `acl.WithRequest`. Nothing caches an
identity across requests, so a membership change applies on the next
request. Code below the edge reads the attached `Request`. If there is
none, it fails closed: affordances deny every field and relation, and
the visibility gate returns `acl.ErrNoIdentity`. The evaluator never
walks membership itself.

## A worked acl.yaml

A small example that exercises every layer of the resolver:

```yaml
description: >          # optional prose: what this deployment's access model is for
  Access model for the ticket tracker. Editors own the backlog; readers and
  the everyone role get scoped read access.

roles:
  everyone:
    read: ["*"]
  reader:
    description: Read-only observer of tickets and features.   # optional prose
    read: [ticket, feature]
  editor:
    description: Backlog maintainer — full CRUD on tickets.     # optional prose
    read: [ticket, feature]
    create: [ticket]
    update: [ticket]
    delete: [ticket]
  triager:
    read: [ticket]
    fields:
      ticket:
        - field: status
          when: "true"

assignments:
  alice: editor              # global grant
  triage-team: triager       # group grant; principals member-of triage-team inherit

role_relations:
  editor-of:                 # an edge of this type confers a role
    confers: editor

inherit_roles_through:
  - belongs-to               # walk these ancestry edges when resolving local roles

# membership_relation: member-of   # optional; the relation walked for group
#                                  # membership. Default "member-of". Set it to
#                                  # a domain relation you already model
#                                  # (e.g. heeft_rol) to avoid a parallel edge
#                                  # system. If you do, gate writes to it the
#                                  # same way (see GUIDE-acl-security).
```

The top-level `description:` and the per-role `description:` are optional
documentation prose. They never affect an authorization decision — the resolver
ignores them entirely — and exist so tooling (the `rela docs` generator) can
narrate the role model in operator-facing documentation. Omitting them changes
nothing.

`membership_relation:` is optional. When omitted (or blank) the resolver walks
`member-of`, so existing policies are unaffected. Only set it to a relation type
your schema **actually defines** and uses for membership (e.g. `heeft_rol`):
the resolver walks exactly that relation, so if you name a type that doesn't
exist — or one your data doesn't populate — the walk finds no edges and group
roles silently never resolve. There's no separate "is this a real relation"
check; the relation simply has to be there.

## A grant that expires

A `role_relations:` entry can carry a `when:` condition on the edge's own
properties. The edge grants its role only while the condition holds. Use it
for access that should end on a date, such as an external auditor who may
read for six weeks.

Declare the date on the relation type in the schema:

```yaml
relations:
  auditor-of:
    label: auditor of
    from: [person]
    to: [project]
    properties:
      valid_until: {type: date}
```

Then name the condition in `acl.yaml`:

```yaml
role_relations:
  auditor-of:
    confers: auditor
    requires_permission: delegate-access
    when: "edge.valid_until >= today()"
```

An auditor with an `auditor-of` edge to a project, with `valid_until:
2026-12-31`, reads the project and everything that inherits from it up to
and including 31 December. From 1 January the edge grants nothing.

The same `when:` works on the membership relation. An expired membership
edge is not walked, so the user loses the group's roles:

```yaml
membership_relation: heeft_rol
role_relations:
  heeft_rol:
    requires_permission: delegate-membership
    when: "edge.valid_until >= today()"
```

### What a condition may say

The condition must translate exactly into a store query, because the same
rule decides list reads, search and single reads. So the policy only loads
when the condition is:

- one comparison, or several joined with `and`;
- each comparison of the form `edge.<property> <op> <value>`, in either
  order;
- on a `date` property with the default `YYYY-MM-DD` format: `==`, `<`,
  `<=`, `>` or `>=` against `today()` or a date such as `'2026-12-31'`;
- on a string or enum property: `==` against a non-empty text.

The policy load fails on anything else, such as `or`, `not`, `~=`, `now()`,
a `datetime` property, a list property or a property the relation does not
declare. A `when:` also needs `requires_permission:` on the same entry,
because whoever can edit the edge can extend the date.

`until` is a reserved word in the condition language, so `edge.until`
cannot be written. Name the property `valid_until` or similar.

### When access ends

rela judges the condition on every request, at the request's read time, by
calendar day in UTC. Access ends at the first request after the condition
stops holding. No scheduled job runs, and nothing needs to be removed. An
open live-update stream re-checks its access on the first change after
midnight UTC.

An edge without the property, or with a value that is not a valid date,
grants nothing.

The condition applies only to the edge that grants the role. The
`inherit_roles_through:` edges below it are walked as before.

`rela acl audit` lists every conditional grant as an `info` finding, so a
reviewer sees which access expires.

## Access that depends on a property

An entry of `read:`, `update:` or `delete:` can carry a `when:` condition on
the entity's own properties. The entry then counts only on the rows that meet
it. Use it for a privacy field, or for records that are closed to edits after
a certain status.

```yaml
roles:
  everyone:
    read:
      - type: initiative
        when: "entity.privacy == 'everyone'"
  team-member:
    read:
      - type: initiative
        when: "entity.privacy == 'team'"
    update:
      - type: initiative
        when: "entity.status == 'draft'"
    delete: [initiative]
    fields:
      initiative:
        - field: title
        - field: budget
          when: "entity.phase == 'planning'"
  owner:
    read: [initiative]
    update: [initiative]
role_relations:
  owns: {confers: owner, requires_permission: delegate-ownership}
```

A team member reads the initiatives whose privacy is `team` or `everyone`,
edits the `team` ones that are still a draft, and deletes the `team` ones.
The owner of an initiative always reads and edits it. Nobody else learns that
a private initiative exists.

A plain entry such as `read: [initiative]` still covers every row. One list
may hold plain entries for some types and conditional entries for others. The
load fails when one role grants the same rows both ways. An entry may name a
face: `type: page@draft`.

### What each condition covers

- **`read:` is the outer limit.** A role never changes an entity that the same
  role cannot read. Above, `delete: [initiative]` covers only the initiatives
  a team member reads through `team-member`.
- **`update:` and `delete:` narrow further.** The read condition and the
  entry's own condition must both hold.
- **`fields:` and `options:` count only where the role may update the row.**
  `visible:` counts only where the role reads it.
- **Roles add up.** A row is readable when one of the user's roles reads it.
  It is editable when one of them both reads it and updates it.
- **The condition is judged on the stored row, before the change.** A team
  member may move a draft to `final`, and cannot edit it afterwards. rela
  asks again inside the write, so an edit that arrives just after another
  user closed the record is refused.
- **Links follow the row they start from.** Adding a relation needs the
  `update:` condition of the source row, or the `read:` condition when the
  role's `update:` has none. Removing one needs the `delete:` condition.
  Here another role of the user may be the one that reads the source row, as
  an owner role does. A permission from [`relation_grants:`](#granting-relation-writes-without-entity-create)
  needs only a source row that one of the user's roles reads. A new entity has
  no stored values yet, so a link created together with it needs no condition.
- **Permissions on an entity and flow steps follow `read:`.** Where a
  permission is checked for one entity, such as a comment permission or the
  guard on a transition, a role's `permissions:` count only if the role reads
  that entity. The same holds for the steps of a flow that name the role.
- **Global permissions do not follow `read:`.** A permission that is checked
  for the user as a whole, such as `history:read` or `requires_permission:` on
  a role relation, counts for every row the user reads through any role.
- **`has_role(...)` does not follow `read:`.** It is true for every role the
  user holds.
- **Undo follows the delete.** Restoring a deleted entity needs the `delete:`
  grant on the values it had.
- **`create:` takes no condition.** There is no stored row yet.
- **`rename:` and `convert:` take no condition of their own.** They follow the
  `read:` condition, and it must hold on every stored face of the entity. A
  rename that the role's `update:` entry allows follows that condition too.

A user who may read a row but not change it gets a `403`, and the app does
not offer the edit. A row the user may not read answers `404`, like one that
does not exist. The `rela` CLI and stdio MCP check `update:` and `delete:`
conditions too. Flow triggers do not, as with every other grant.

### What the condition may say

The same rules apply as for [a grant that expires](#a-grant-that-expires),
with `entity.` in front of the property:

- one comparison, or several joined with `and`;
- `==` against a non-empty text, on a text or enum property. An enum value
  must be one the property declares;
- `==`, `<`, `<=`, `>` or `>=` against `today()` or a date, on a `date`
  property.

Anything else fails the policy load: `or`, `not`, `related(...)`,
`current_user`, a list, a number, a roll-up. To give access under either of
two conditions, write two entries.

The load also fails when the condition reads a property that the same role,
or a client baseline, hides with `visible:`, because the rows a user sees
would then give the hidden value away. It fails on a role that combines a
conditional `read:` with `"*"` in `update:`, `delete:`, `rename:` or
`convert:`. Name the types instead.

### Before you turn it on

An unset property meets no condition, and a default in `schema.yaml` does not
count. So fill in the property on existing records first, for example with a
data migration. `rela acl audit` counts the rows that have no value.

Decide who may change the property itself. Whoever can write `privacy`
decides who reads the record. Give a role a `fields:` block that leaves the
property out when it may edit the record but not its privacy. The audit lists
every role that can write such a property, also one that may do so only under a
`when:`.

A `related(...)` filter follows the condition too: it counts a record only
when the user may read it. The same goes for the tasks of a flow run. A record
that stops meeting the condition counts as not there, so `not related(...)`
then passes. Some policies, such as one with `inherit_roles_through`, cannot be
combined with such a filter: the request then fails with HTTP 422. See
[Where `related(...)` works](schema.md#where-related-works) for the cases.

## How field blocks combine across roles

A role's `fields:`, `visible:` and `options:` blocks narrow what that role
gives for one entity type. A principal often holds several roles on the same
row: a global role from `assignments:`, a group role, and a role conferred by
an edge such as `watches`. The result is the **union** of what each role
gives, per dimension:

- A role with a block gives what the block grants on this row.
- A role without a block gives the whole dimension, if it holds the
  dimension's verb on the row's type and face. The verb is `read` for
  `visible:`, `update` for `fields:` and `options:`, and `create` for
  `fields:` and `options:` when the row is being created.
- A role that holds neither gives nothing.

So gaining a role never removes a field. In the example above, a member of
`triage-team` who is also an `editor` may write every ticket field: the
editor's `update: [ticket]` covers them all, and the triager's block cannot
take that away. A member who is only a triager may write `status` alone.

A relation grant's `fields:` list follows the same rule for the relation's meta
fields. Once a role lists meta fields for a relation type, a meta field that no
role grants is read-only. This includes a meta key the schema does not declare.
Every meta field stays writable for a global role that holds `update` on the
source entity's type and either has no `relations:` block for it or has a grant
for that relation type without a `fields:` list. A global role whose
`relations:` block does not list the relation type counts too. A grant whose
`when:` fails does not count. A role conferred on the row by a role relation
does not count when it names no grant for the relation type; its own passing
grant still counts, including the meta fields it lists (BUG-J788RRX). The
order properties (`_order_out`, `_order_in`) are positions, not content:
they stay writable unless a `fields:` list names them. Once a list names one,
a position move needs that grant for the source of every edge it
rewrites. On the incoming side that includes other sources' edges. An
explicit order write whose renumber would rewrite another source's edge needs
the same grant, and update on that source; without them the write is refused
with 403. Edges whose source the caller cannot read are left alone. The rule
applies to the data-entry API and to MCP on rela-server.

```yaml
roles:
  triager:
    update: [ticket]
    relations:
      ticket:
        - relation: blocks
          fields:
            - field: reason   # `reason` only; every other meta field is read-only
```

> **Changed:** earlier versions left every meta field that no role named
> writable. Add the meta fields a role may write to its `fields:` list.

Creating and removing an edge follow the same union. A `relations:` block
closes only the relation types it lists; unlike an entity `fields:` block, it
leaves every other relation type open for that role. Once some role on the row
lists a relation type, a global role that does not list it may still create
such an edge when it holds `create` on the source entity's type, and remove
one when it holds `delete`. These are the verbs the relation write check asks
for. On a type with faces the role needs the verb on every face, as the write
check does, except for a `scope: content` edge, which needs it on the source
entity's own face. A role conferred on the row by a role relation does not count
here, because that check counts global roles only. So gaining a role usually
does not take away a relation write another role allowed. There are two known
exceptions. A role that may write a relation type only through a
`relation_grants:` permission does not count in this union, so another role's
restricting `relations:` block still narrows it (BUG-AW2HFB5). For meta fields,
a grant whose `when:` fails and that names no `fields:` leaves meta writable for
that role alone, but does not count in the union (BUG-RFQ83LV).

```yaml
roles:
  editor:
    create: [ticket]
    delete: [ticket]
  triager:
    update: [ticket]
    relations:
      ticket:
        - relation: blocks
          create: false   # a triager alone may not add blocks edges
```

A principal who is both `editor` and `triager` may add and remove `blocks`
edges: the editor's grants cover them, and the triager's block cannot take
that away. These rules hold on every path that writes for a caller; see
[Relation rules on every write path](acl-security.md#relation-rules-on-every-write-path).
The rule that a role conferred on the row does not count applies
only to a conferred role that names no grant for the relation type. A
conferred role whose own grant for the type passes still counts for create,
remove and the meta fields it lists (BUG-J788RRX).

> **Changed:** earlier versions let the `triager` block above stop the editor
> from adding `blocks` edges. They also let a role conferred on the row that
> names no grant for the relation type make a meta field writable that a
> global role's `fields:` list left out.

Face-qualified grants count only on their face: a role with
`read: ["policy@published"]` and no `visible:` block shows every field of a
published policy and nothing of a draft. A client ceiling is applied after
the union and can only remove.

### A field block for one face

A `fields:` or `options:` block may be keyed `type@face` instead of `type`.
Such a block applies only on rows of that face. This lets a role write one
field of a published face while the rest of that face stays read-only:

```yaml
roles:
  signer:
    read: [ticket]
    update: [ticket@draft, ticket@published]
    fields:
      ticket@published:   # on the published face, only this field
        - field: signed_copy
```

A `signer` may change every field of a draft, and on the published face may
only attach or remove `signed_copy`. When a role has both a `ticket` block and
a `ticket@published` block, a published row gets the union of the two. On a
face that no block of the role names, the role has no block, so the rules
above apply.

### The body text in a field block

A `fields:` block also covers the body text (the markdown below the
properties). The block names it `_content`. A role whose block applies to a
row may change that row's body only when the block lists `_content`. In the
example above, a `signer` cannot change the text of the published ticket. To
let it, add the body to the block:

```yaml
    fields:
      ticket@published:
        - field: signed_copy
        - field: _content
```

A `when:` on the `_content` grant works as on any other field. A role without
a `fields:` block may change the body wherever it may update the row, and
roles combine by union as for properties. The rule applies when a row is
changed, not when it is created. Sending the body unchanged, as a form save
does, is not a change. `_content` is accepted only in `fields:` blocks, and no
schema property may be named `_content`.

A copy that is declared in the schema, such as promoting a draft to the
published face, still replaces the published body. The copy's own guard and
the role's `update` grant on the face decide it, not the `fields:` block. For
a role with this block, the declared copy can therefore change published
text even though a direct edit through a field-checked path cannot.

**Upgrading.** Before this rule, a `fields:` block did not cover the body. A
role with a block could change the body of every row it could update. Such a
role now gets `field-affordance:read-only:_content` when it changes the body.
Add `- field: _content` to the block if the role should keep that ability.

The key must name a declared face of a type that declares `faces:`, or the
policy fails to load. `visible:` and `relations:` blocks accept only a bare
type key.

The `everyone` role takes part like any other role. If it holds `read` on a
face of a type and has no `visible:` block for that type, every other role's
`visible:` block restricts nobody on that face. The same holds for `update`
or `create` and the `fields:` and `options:` blocks. `rela acl audit` reports
this as `A14-everyone-opens-field-block`, and rela logs it as a warning
when it loads `acl.yaml`.

## Naming an abstract type

A schema can declare an abstract type with variants, such as `task` with
`isms.task` and `projects.task` (see
[Namespaces and variants](schema.md#namespaces-and-variants)). In
`acl.yaml` the abstract name stands for all its variants. rela rewrites it
when the policy loads, so `read: [task]` becomes
`read: [isms.task, projects.task]`.

When a per-type map names both `task` and `isms.task`, the variant's entry
wins. A ceiling's `redact:` is the exception: the variant keeps the abstract
entry's redacted fields as well. `user_entity_type` names one type, so an
abstract name there fails the load.

## Scoping a grant to a content state

If a type declares `faces:` (see the
[Schema Reference](schema.md#content-states-and-worlds)), a grant may
name one face, and a role may be granted the right to select a world:

```yaml
roles:
  reader:
    read: [policy@published, "world:published"]   # the published face, via the published world
  publisher:
    update: [policy@published]                    # may write the published face
```

A `type@face` entry scopes an ordinary grant to one face. A `world:<name>` entry
in `read:` grants the right to select that world with `?world=`. The two do
different jobs. The world grant selects a lens and does not by itself keep a
role away from content, because a caller who omits `?world=` is not asking for
a world. The face grant is what gates the draft on every read path.

**A write grant on a faced type must name the face.** A type that declares
`faces:` stores every row under a face name and nothing at the bare coordinate,
so a bare `update: [policy]` would match no row. It is therefore a load
error that names the grant and its replacements. Write
`update: [policy@draft]` for each face the role may change. The
[ACL: Security Hardening guide](acl-security.md#scoping-a-grant-to-a-content-state)
has the full table.

**A rename names the type, never a face.** A rename moves every face of an
entity, including faces the caller cannot read, so it is granted for the whole
entity: `rename: [policy]` (or `rename: ["*"]`). Face grants do not grant it,
and `rename: [policy@draft]` is a load error. On a faceless type `update:`
grants a rename as well.

**Reads and writes default differently, deliberately.** A bare `read: [policy]`
covers *every* face. A bare `update: [policy]` covers only the unnamed state a
faceless type has. A world never serves that state when its chain names a face,
so a read grant narrowed to it would read nothing under any world. Writes
address a face by id and never pass through a world, so they can safely stay
narrow.

The practical consequence is that adding `faces:` to a live type does **not**
tighten existing read grants. If you need a role kept away from drafts, name the
face it may read.

A `world:` grant must name a declared world. The empty name and the `world:*`
glob are rejected when the policy loads, because a glob would silently absorb
worlds declared later. The default world needs no grant beyond an ordinary read
grant.

## Granting relation writes without entity-create

A relation write is gated on the verb grant for the **source entity's type**.
`alice --spawnt--> TAAK-1` is a *create* checked against `terugkerend` — so the
only way to let a principal add that edge used to be granting it
`create: [terugkerend]`, i.e. authority to create `terugkerend` entities it was
never meant to have.

`relation_grants:` names a permission per relation type instead:

```yaml
relation_grants:
  spawnt:
    create: create-spawnt
    update: edit-spawnt
    delete: remove-spawnt

roles:
  scheduler-system:
    read: ["*"]
    create: [taak]          # entities it may create
    update: [taak, terugkerend]
    permissions: [create-spawnt]   # edges it may add
```

The scheduler can now write `spawnt` edges and still cannot create
`terugkerend` entities.

A shorthand covers all three verbs:

```yaml
relation_grants:
  spawnt:
    permission: manage-spawnt
```

The shorthand and the per-verb keys are mutually exclusive — a policy setting
both is rejected at load, with the expansion spelled out so you can paste it in
and change the one verb you meant.

### It only ever widens one thing

A `relation_grants:` permission is an **alternative satisfier of the source-type
verb grant**, never a bypass. The full decision is a conjunction:

```text
allow = (delegate-X satisfied, or not configured)
      AND the client ceiling permits the verb
      AND (a role grants the verb on the source type OR this block does)
```

A role with a [conditional grant](#access-that-depends-on-a-property) counts only
for a source row its conditions admit.

So it cannot let a client escape a `client_baselines:` ceiling, and it cannot
satisfy a `requires_permission:` delegate gate. A ceiling can let the edge
through on its own terms with `relation_writes:`; see [Letting a client
write one kind of edge](#letting-a-client-write-one-kind-of-edge). It is also inert when the source
entity's type cannot be resolved (a missing or unreadable source): an
unresolvable source stays a denial rather than becoming a free pass.

### Role-conferring relation types are refused

Creating some edges *grants roles*, so a permission to write them is a
permission to promote yourself. The policy refuses to load if
`relation_grants:` names one of:

- the membership relation (`member-of`, or whatever `membership_relation:` says)
  — group roles come from walking it;
- anything in `inherit_roles_through:` — local roles are conferred across it;
- a `role_relations:` entry with `requires_permission:` — that gate is the
  tamper-resistance, and a second rule about the same type only obscures which
  one applies.

Grant the entity-type verb for those, so the existing delegate-X hardening still
does its job.

### There is no `read:`

Relation visibility is *derived*: a relation is visible exactly when **both** its
endpoints are. An independent read grant would let someone see that an edge
exists — and therefore that an entity they cannot read exists. `read:` is
rejected at load. To hide edges, hide an endpoint.

### Cascade delete needs the relation grants too

Deleting an entity with `cascade` destroys its incident edges, so the principal
must be allowed to delete each of them — otherwise deleting an entity would be a
back door to removing edge types you hold no `delete` grant on.

A single denial fails the **whole** delete; nothing is written:

```console
$ rela delete REQ-1 --cascade
cannot delete REQ-1: its incoming addresses relation from DEC-1:
forbidden: no role grants delete on relations from type "decision"
```

Two consequences worth knowing:

- An entity delete can now fail on a *relation* grant. If a cascade that used to
  work starts failing, the fix is a `delete:` grant (or a `relation_grants:`
  entry) for the relation type named in the error — not a broader entity grant.
- Each relation is checked against **its own source type**, the same subject you
  would face deleting that edge directly. An incoming edge is therefore checked
  against the type at the *other* end, not against the entity being deleted.

The check runs inside the store transaction that performs the delete, so an edge
created concurrently cannot slip past it.

### Checking it

Ask the gate directly:

```console
$ rela acl can-relation system:scheduler create spawnt --from TERUG-1
ALLOW: system:scheduler can create a spawnt edge from TERUG-1 (terugkerend).
      via relation_grants — permission "create-spawnt"
```

A deny names the gate that refused and quotes its reason, which matters because
each one needs a different fix:

```console
$ rela acl can-relation system:scheduler create spawnt --from TERUG-1
DENY: system:scheduler cannot create a spawnt edge from TERUG-1 (terugkerend).
      no role grants create on relations from type "terugkerend"
      (rule_kind=role-grant rule_id=-)
```

| `rule_kind` | What refused | Fix |
| --- | --- | --- |
| `delegate-permission` | the `requires_permission` gate on a role-relation | grant that permission |
| `client-ceiling` | a `client_baselines:` attenuation | widen the baseline, or use a scope |
| `write-mode` | the client is in proposal mode (`writes: propose`) | none; the client may not write live |
| `role-grant` | no source-type verb grant, and no relation permission held | grant the permission named in the reason |

It exits non-zero on deny, so it works as a CI gate. There is no `read` verb —
relation visibility is derived from both endpoints.

`relation_grants:` names permissions but does not grant them, so a block no role
backs is **inert**: writes silently fall back to the source-type verb grant.
`rela acl audit` reports that as `A6b-inert-relation-grant`.

One caveat when upgrading: an older binary does not know the `relation_grants:`
key and warn-and-ignores it. `rela acl can-relation` is the reliable check that
the grants are actually being enforced by the binary you are running.

## Resolving the principal to a user entity

By default `principal.User` is whatever the entry point stamped — for the
data-entry server that is the reverse-proxy header value verbatim (e.g.
`X-Forwarded-User: jvloothuis@sourcehaven.nl`). Assignments and membership
walks then match on that raw string, which forces operators to either
duplicate every human's identity in `acl.yaml` or rewrite headers in the
proxy.

When your graph already models people as entities (an ISMS `persoon`, a
`user` type), set two coupled keys so the resolver consults the graph
instead:

```yaml
user_entity_type: persoon
principal_property: email      # persoon.email holds the header value
membership_relation: heeft_rol
assignments:
  ROLE-MD: md
```

At the start of each request the resolver looks the raw principal up
against `persoon.email`. On **exactly one** match it substitutes that
entity's ID for `principal.User` for the rest of the request, so
membership and local-role walks operate from a real entity:

```text
Header (jvloothuis@sourcehaven.nl)
   └─ property lookup on persoon.email ─▶ PERS-JV
         └─ walkMembers via heeft_rol ─▶ ROLE-MD ─▶ role md
```

Rules and fallbacks:

- **Both keys required.** With `principal_property` unset, behaviour is
  byte-for-byte identical to before — the raw string is used as-is.
- **`principal_property` must be `unique: true`** on `user_entity_type`
  in the schema (enforced at boot). A non-unique key admits duplicates,
  which makes resolution ambiguous. See GUIDE-acl-security for how the
  uniqueness constraint is enforced on writes.
- **`user_entity_type` must be faceless** (enforced at boot). Two faces of
  one entity could carry different `principal_property` values, so a
  principal would not resolve to one identity. Group types and the
  membership relation have the same rule; see GUIDE-acl-security.
- **No match** keeps the raw principal — so an assignment keyed on the raw
  UPN (`assignments: { jvloothuis@sourcehaven.nl: md }`) still works as a
  break-glass escape hatch for identities not yet in the graph.
- **Multiple matches** (a data-integrity failure) keeps the raw principal
  and logs a warning; the resolver refuses to guess which entity is meant.
- **Lookup errors** keep the raw principal (fail-open to pre-feature
  behaviour) so a transient store hiccup never locks everyone out.

The audit log records both identities: `user` is the resolved entity ID
and `raw_user` is the original header value, so an operator can trace what
authenticated and what it resolved to without a graph round-trip.

For large user-entity sets, push the property equality into a backend
index — see GUIDE-acl-security.

## Roles from a verified identity assertion

When rela runs behind an OIDC identity proxy that signs an identity
assertion (see GUIDE-server-security for the `--jwt-*` flags), the
assertion's `roles` claim can grant policy roles directly — so an
operator maintains group membership in the IdP rather than restating it
per-user in `assignments`.

```yaml
asserted_role_assignments:
  admin: editor                # a claim value → one role
  compliance: [editor, auditor] # …or several
```

A claim value never names a rela role directly: it selects an entry the
operator wrote here. An IdP therefore cannot grant a role the deployment
did not choose to expose, however its own role names change.

Rules and fallbacks:

- **Verified assertions only.** Roles are populated exclusively by the
  JWT resolver, after signature verification. The `--principal-header`
  path and direct-loopback requests never carry roles, and no header is
  read as a role source. This is enforced by the type system, not by
  convention — see the `internal/principal` package doc.
- **Absent key ⇒ no-op.** A policy without `asserted_role_assignments`
  behaves byte-for-byte as before.
- **No match** grants nothing; an unmapped claim is simply ignored.
- **Undeclared target role** is dropped silently at resolution, matching
  how `assignments` treats an unknown role name.
- **Exact matching after trimming.** Surrounding whitespace is stripped
  from both the policy key and the incoming claim, so a padded key like
  `"  admin  "` still matches the claim `admin`. Matching is otherwise
  exact — `Admin` does not match `admin`. A key that is blank after
  trimming is rejected at load, since it could never match and would
  sit inert.
- **`everyone` is rejected as a target** — it already applies to every
  principal, so granting it from a claim would double-report the role
  with no effect.
- **Multiple claims accumulate.** A principal holding `["admin",
  "compliance"]` gets the union of both mappings, deduplicated.
- **No user entity required.** A verified principal whose subject
  resolves to no `user_entity_type` entity still receives its asserted
  roles — this is an SSO-provisioned user's first request. It does not
  receive anything keyed on a graph entity (local roles, ancestry).

Asserted roles are attributed with source kind `asserted`, carrying the
claim that granted them, so `rela acl who-can` and the audit log
distinguish "granted by our policy" from "granted by a claim in a token".

`rela acl who-can` reports these in a **separate** section from the
`everyone` grant, and deliberately does not enumerate holders: whoever
presents the claim gets the role, and that population lives in the IdP,
not the graph. Listing them as principals — or folding them into the
`everyone` line — would tell an operator the grant reaches everybody.

The assertion's `org_id` / `org_slug` are recorded on the principal for
audit attribution. **Nothing evaluates them** — see GUIDE-acl-security.

Given the graph:

```text
alice ──member-of──▶ triage-team
bob ──member-of──▶ triage-team
bob ──editor-of──▶ PROJ-42
PROJ-42 ◀──belongs-to── TKT-001
```

The resolver's decisions:

- **Alice on TKT-001 / Update:** `Allow`. Attributions:
  `(editor, Global)`, `(triager, Group{triage-team})`,
  `(everyone, Global)`. `editor.write` includes `ticket` → allowed.
- **Bob on TKT-001 / Update:** `Allow`. Attributions:
  `(triager, Group{triage-team})`,
  `(editor, LocalViaAncestor{ancestor=PROJ-42, relation=editor-of})`,
  `(everyone, Global)`. `editor` came in via the `editor-of` edge
  to PROJ-42 plus the `belongs-to` inheritance from TKT-001.
- **A drive-by anonymous request:** `Deny`. `ErrUnstampedPrincipal`
  surfaces; the request never reaches `AuthorizeWrite`.

## Restricting a client below its user

Everything above answers "what may this *person* do". Client attenuation
answers a different question: **what may this person do *through this
client*.**

The case is any external tool acting on a person's behalf — an MCP
server, a CI script, an integration, a personal access token pasted into
something you did not write — where you want a *guarantee* about what it
can reach, independent of how much the person driving it can reach.

Concretely: an HR user connects an MCP server. It acts with their
identity, so by default it can read `person.salary`, and it can delete
things, because they can. Client attenuation lets an operator say: this
client sees less, and can destroy less, than the person driving it.

The guarantee is what matters. Trusting the tool to behave, or the
person to only ask it for safe things, is not one — a ceiling holds
regardless of what the tool does or is told to do.

```yaml
client_baselines:
  apps:
    applies_to: [app]          # matches the verified principal_type claim
    deny_write: ["*"]          # read-only
    redact:
      person: [salary, bsn]    # hidden even though the user may see them

scope_grants:
  rela.tickets.write:          # matches a value in the `scope` claim
    update: [ticket]           # hands one capability back
```

The whole model is one line:

```text
effective = user_grants ∩ (baseline ∪ matched scope_grants)
```

Read as a diagram — what the client actually gets is the overlap, and
nothing outside the user's own circle is reachable at all:

```mermaid
graph LR
    subgraph U["What the USER may do"]
        direction TB
        UO["person.salary · delete ticket<br/>(user-only: the ceiling removes these)"]
        E["EFFECTIVE<br/>read ticket · read person.name<br/>update ticket via scope"]
    end
    subgraph C["What the CEILING permits<br/>baseline ∪ scopes"]
        direction TB
        CO["types the user was never granted<br/>(named by the ceiling, but the user<br/>lacks them — so still denied)"]
    end
    E -.->|"the overlap IS the answer"| C

    style E fill:#c8e6c9,stroke:#388e3c,stroke-width:2px
    style UO fill:#ffe0b2,stroke:#e65100
    style CO fill:#eceff1,stroke:#90a4ae,stroke-dasharray: 4 3
```

`CO` is the half that trips people up: a ceiling naming a capability
does not confer it. Listing `read: [audit-record]` in a baseline grants
nothing to a user who was never granted audit-records — the ceiling is
an upper bound, never a source.

Two consequences follow, and both matter:

- **A ceiling never grants.** The intersection with the acting user's
  own grants means a token cannot exceed its user, whatever it claims.
  A read-only user presenting a write scope still cannot write.
- **More scopes never means less access.** Scopes union, so adding one
  can only widen — within the ceiling. A client is never broken by
  gaining a scope.

### Selecting a baseline

`applies_to` lists the `principal_type` values a baseline covers.
**The sets must be disjoint** — overlap is a startup error — so exactly
one baseline matches any request. There is deliberately no precedence
rule to learn, and no way for a more specific baseline to silently
widen a narrower one.

A `principal_type` that matches no baseline is **unrestricted**. That
is what makes an interactive `user` token, a `--principal-header`
deployment and a proxy that models no principal type all work with no
special-casing. `rela acl audit` reports a baseline that covers
nothing, since that is a policy gap rather than a runtime error.

rela assigns the `webhook` principal type to both declarative hooks
(`POST /hooks/<id>`) and the identity provider (IdP) receiver
(`POST /webhooks/idp`). A baseline with `applies_to: [webhook]` limits
both. If you use IdP sync, make sure the baseline allows the reads and
writes your sync script needs.

Use `system:webhook:<id>` for a declarative hook and
`system:webhook:idp:<event>` for an IdP event in `assignments:`.
For example, replace `webhook:membership.created` with
`system:webhook:idp:membership.created`. rela moves legacy grants to the
reserved name when loading the policy. Conflicting roles for the two
names cause a startup error.

The following baseline limits both receivers to incident records.

```yaml
client_baselines:
  hooks:
    applies_to: [webhook]
    read: [incident]
    create: [incident]
    update: [incident]
    deny_delete: ["*"]
    deny_permissions: ["*"]
```

There is one type for all hooks, not one per hook. The ceiling is the
upper bound for the class. Each hook already has its own identity, so give
a hook that needs less access its own role in `assignments:`. See
[Webhooks](webhooks.md#acl) for what the ceiling covers.

### Two spellings, per type

Each axis takes either an allowlist or a denylist — never both for the
same axis (or, for fields, the same type); declaring both is a load
error rather than a merge rule to memorize.

| Allowlist — fail-closed | Denylist — low-effort |
|---|---|
| `read: [ticket, person]` | `deny_read: [audit-record]` |
| `update: [ticket]` | `deny_update: ["*"]` |
| `visible: {person: [name]}` | `redact: {person: [salary]}` |
| `permissions: [history:read]` | `deny_permissions: [history:read]` |

The difference is what happens to a property **added to the schema
later**:

- `visible:` is **closed-world**. It names the complete permitted set,
  so a new property is hidden from the client automatically. Nobody has
  to remember to redact it.
- `redact:` is **open-world**. It hides only what it names, so a new
  property stays visible.

Pick `visible:` for a type whose safe set is small and whose sensitive
set is open-ended; pick `redact:` for a type with two sensitive columns
and many harmless ones.

`deny_write: ["*"]` is shorthand for denying create, update and delete —
"read-only client" should not take three lines.

**An omitted axis is inherited**: the block does not narrow it. A
baseline that only hides two fields stays two lines long instead of
restating the schema.

### Scopes re-open

A scope grant lists what it hands back, in the allow spellings only. A
deny inside a `scope_grants` block is a load error: a scope exists to
re-open, and "re-open nothing" is what omitting it already says.

`rela acl audit` flags a scope that re-opens something no baseline
closes. That check earns its place because the symptom is invisible —
the capability *is* present, so the scope looks like it works, right up
until someone writes a second one that genuinely depended on a baseline
closing something first.

**A baseline denial is a default, not a floor.** Any scope naming a
capability re-opens it, including one the baseline explicitly denied;
there is no way to mark a denial un-carve-out-able. That is safe because
the floor is the acting *user* — everything is still intersected with
their own grants, so no scope reaches past what they hold. But read a
baseline denial as "off unless a scope turns it on". If a capability
must never reach a client class, do not write a scope grant naming it.

### Letting a client write one kind of edge

A ceiling checks a relation write against the edge's **source** type. An
agent that may only create tasks therefore cannot assign a person to a task
(`person --responsible_for--> task`): the ceiling asks for `create` on
`person`. Allowing that would also let the agent create people and write
every other edge from a person.

`relation_writes:` lists relation types whose edges pass the ceiling
whatever their source type:

```yaml
relation_grants:
  responsible_for:
    create: assign-work
    update: assign-work
    delete: unassign-work

client_baselines:
  agents:
    applies_to: [agent]
    create: [task]
    update: [task]
    relation_writes: [responsible_for]
```

The agent can now create, update and delete `responsible_for` edges, and
still cannot create, update or delete a `person`.

- **The edge still needs the relation grant.** When the ceiling closes the
  verb on the source type, only the `relation_grants:` permission can allow
  a listed edge. A user who may create people but does not hold
  `assign-work` gets no edge through this client. When the ceiling leaves
  the verb open, the edge is decided as without the key.
- **Only a type with a `relation_grants:` entry may be listed.** Anything
  else is a load error, and so is a wildcard or a face.
- **A relation that confers a role can never be listed.** That covers every
  `role_relations:` entry, gated or not, the membership relation and the
  relations in `inherit_roles_through:`. Listing one is a load error.
- **To limit verbs, use the permissions.** The list covers create, update
  and delete. Give each verb its own permission in `relation_grants:`, and
  withhold one with `deny_permissions:`, for example
  `deny_permissions: [unassign-work]`. This limits the edge only where the
  ceiling also closes that verb on the source type.
- **A content-scoped edge still needs update on its face.** An edge that
  belongs to one face of the source needs the ceiling to allow `update` on
  the source type.
- **A scope can add a relation type.** `relation_writes:` is allowed in
  `scope_grants:` and adds to the baseline's list. `rela acl audit` reports
  such a scope (A12) when no baseline closes any write verb, because the
  entry then changes nothing.
- **Deleting an entity removes its listed edges.** When the client may
  delete a task, deleting it also deletes the task's `responsible_for`
  edges, as long as the user holds the relation grant's delete permission.
- **Omitting it changes nothing.** Without the key, relation writes follow
  the source-type rule as before.

### What it does not do

- **`principal_type` and `scope` come only from a verified assertion.**
  The same trust boundary as asserted roles, enforced by the type
  system. See GUIDE-acl-security. The one exception is `webhook`, which
  rela derives from the reserved `system:webhook:` name. No caller can
  assert that name, and a claim cannot change the type it derives.
- **stdio MCP is not covered.** It has no authentication at all, so
  there is no verified claim to key on. The remote endpoint
  (`rela-server -mcp`) carries a verified JWT, so a ceiling applies
  there.
- **`Tool` is not a selector.** rela stamps it (`mcp`, `cli`,
  `data-entry`), but the entry-point binary asserts it rather than an
  IdP signing it. Mixing a spoofable key with signed claims in one
  mechanism invites leaning on the weak one.
- **Relation *meta* fields are not attenuated.** A ceiling's `visible:` /
  `redact:` cover entity properties. Per-relation meta-field visibility
  is a separate grant vocabulary (`relations:` on a role — not the top-level
  `relation_grants:` block, which gates relation *writes*), and a client
  ceiling has no equivalent — so a restricted client sees the same
  relation meta a role grants it. Row-level `deny_read` still applies to
  both endpoints, so a hidden entity's edges stay hidden.

To see what a client actually gets, ask:

```console
$ rela acl map --principal alice --as app --scope rela.tickets.write
Effective access for alice — verbs: read, create, update, delete
  as client type "app" with scopes rela.tickets.write — client baseline "apps" is applied below.
      person
          read (all person): role hr [global]
      ticket
          read (all ticket): role hr [global]
          update (all ticket): role hr [global]
```

Alice's own `hr` role also grants `create` and `delete` on tickets and
`update` on people. They are absent here because the `apps` baseline
denies writes and only `rela.tickets.write` was handed back.

## How to read a deny

A `403` from a write looks like this on the wire:

```json
{
  "type": "https://rela.dev/errors/forbidden",
  "title": "Forbidden",
  "status": 403,
  "detail": "role 'reader' does not grant write on 'ticket'",
  "instance": "/api/v1/tickets/TKT-1",
  "rule_kind": "role-grant",
  "rule_id": "reader"
}
```

The wire body is **deliberately terse**: it names the rule that fired
but not the attribution chain — leaking that would tell an attacker
how the principal-to-role topology is structured. The same denial in
the audit log carries the full attribution set:

```text
ts=... user=alice tool=data-entry op=update id=TKT-001
  outcome=denied rule_kind=role-grant rule_id=reader
  attribution="(reader, Global), (everyone, Global)"
```

So an operator investigating "why was alice denied?" reads the audit
log, sees the role set the resolver considered, and can fix either
the policy (give alice editor) or the graph (add alice to a group
that has it).

## What each role can read of labeled data

When the project has a `classification.yaml`, `rela acl audit` also lists
what each role can read of the data it labels: fields with a label, and
fields a role can combine into a derived label, per record or per person.
Each role is checked alone and through every client baseline and scope,
with every `when:` counted as granted. These findings are low severity and
never change the exit code; `--no-classification` leaves them out. See
[Data Classification](classification.md#rela-acl-audit).

## Where to read next

- [GUIDE-acl-security] — hardening notes for operators: member-of
  trust boundary, why nil Subject panics, why malformed `acl.yaml`
  fails boot, and the full read/write table for face-scoped grants.
- [GUIDE-schema] — declaring `faces:` and `worlds:`, which is what
  makes a `type@face` grant meaningful in the first place.
- [How To Publish Content with Faces and Worlds](content-states.md) — a
  complete setup, from the schema through the grants to the web app.
- [CON-authorization] — the underlying concept and vocabulary.
