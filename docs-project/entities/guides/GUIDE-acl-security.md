---
id: GUIDE-acl-security
type: guide
title: "ACL: Security Hardening"
status: published
order: 21
audience: advanced
summary: "Operator's hardening guide for rela's ACL system: group membership trust, fail-loud boot, audit-isolation invariants"
---

This guide covers the security properties an operator running
rela with an `acl.yaml` needs to understand. Read [GUIDE-acl-overview]
first; this assumes you know the resolver vocabulary.

## Hardening the membership relation

rela's v1 ACL confers group roles by walking the **membership
relation** from the principal — the relation type named by
`membership_relation:` in `acl.yaml`, default `member-of`. By default
that relation is a regular relation type — there is no built-in
restriction on who can create one. **If you use groups in
`assignments`, you must gate writes to the membership relation**, or
any user who can create such a relation can grant themselves any role.

The simplest hardening is to require a `delegate-membership` permission
on the relation and grant it only to administrative roles:

```yaml
role_relations:
  member-of:
    requires_permission: delegate-membership

roles:
  admin:
    permissions: [delegate-membership]
    create: ["*"]
    update: ["*"]
    delete: ["*"]
    read: ["*"]
```

With that in place, only principals who hold `delegate-membership`
(directly or via inherited role) can add someone to a group.
Operators of single-user instances who don't use groups can ignore
this; the moment you add an `assignments` mapping for a group, this
is mandatory.

### The gate covers every verb

`requires_permission:` takes one permission name, and it gates **all**
write verbs on the relation — create, update and delete alike. There is
no `create:`/`update:`/`delete:` form here, and that is deliberate: the
escalation this gate stops is a *create*
(`alice --member-of--> admins`), so a policy gating only some verbs
would read as hardened while stopping nothing. Removing a conferred
edge is an availability attack in its own right, so `delete` is not
safely left open either. Naming the permission after a verb
(`member-of:create`) is therefore misleading — prefer
`delegate-membership`, which says what holding it lets you do.

Writing a verb key under `role_relations:` is refused at load rather
than ignored, so a policy that reaches for one fails loudly instead of
booting un-gated:

```console
$ rela acl audit
appbuild: load acl.yaml: acl: parse /srv/rela/acl.yaml: role_relations:
"create" is not supported — `requires_permission:` gates ALL write verbs
on a role-conferring relation, by design. Per-verb permissions are
`relation_grants:`, which is refused on a type that confers a role
```

The policy fails to load at all, so this stops the server rather than
only the linter — which is the point: an un-gated membership relation
should not boot.

### A conferring relation points from the member

A `role_relations` entry with `confers:` gives a role to the source of the
edge, on the target. The resolver looks for an edge from the principal, or
one of its groups, to the entity. An entry whose relation runs the other way,
for example `toegewezen_aan` from an asset to a person, never matches. It
still costs a lookup per member for every entity checked. When
`user_entity_type` is set, rela logs a warning at load for an entry whose
declared source types include no user or group type:

```text
level=WARN msg="appbuild: ACL role relation can never confer its role: ..." relation=toegewezen_aan
```

Per-verb relation permissions do exist — as `relation_grants:`, covered
in [GUIDE-acl-overview]. They apply only to relation types that do
**not** confer a role; naming a gated `role_relations:` type there is
refused, so the two can never disagree about one relation.

If you point `membership_relation:` at a domain-specific relation
(e.g. `heeft_rol` in a Dutch-language ISMS), the same hardening
applies to *that* relation — the `requires_permission` gate must name
the relation you actually configured:

```yaml
membership_relation: heeft_rol
role_relations:
  heeft_rol:
    requires_permission: delegate-membership
```

The `rela acl audit` linter (below) flags an un-gated membership
relation — default or configured — as a high-severity finding, so run
it after editing `acl.yaml`.

You do not have to remember to run it, though: whenever rela loads a
policy whose `assignments` confer a **privileged** role while the
membership relation is un-gated — at server startup, and equally when a
CLI command builds the full service bundle — it logs a prominent
warning naming the relation and the fix. (Surfaces that inject their
own ACL instead of loading the policy, such as the server's read-only
mode, do not evaluate it and stay silent.) The server still boots — the
gap is pre-existing, and in a single-team deployment where everyone who
can write to the project is already trusted, it may be an acceptable
risk you have consciously taken. The warning exists so it is a choice
rather than an oversight.

A group assigned a **read-only** role does not trigger the warning (or
the audit finding): granting yourself read access to something you were
going to be shown anyway is a visibility decision, not an escalation
path. Both the warning and the linter evaluate the same predicate, so
they never disagree.

### A grant with a `when:` condition

A `role_relations:` entry may carry `when:`, a condition on the edge's own
properties such as `edge.valid_until >= today()` (see [GUIDE-acl-overview]).
The policy refuses a `when:` without `requires_permission:`. The gate covers
the condition properties too: anyone who can edit the edge can move its date,
so extending access needs the same permission as granting it.

The condition fails closed. An edge without the property, or with a value
that is not a `YYYY-MM-DD` date, grants nothing. The policy refuses any
condition the store cannot answer exactly, so list reads, search, single
reads and the Go checks all apply the same rule. Nothing evaluates it per
row in Go.

rela judges the condition at each request's read time, by calendar day in
UTC. Access ends at the first request after the condition stops holding.
There is no expiry job and no cached grant: the identity is resolved again on
every request. A request without a read time grants nothing through a
conditional edge. An open event stream re-derives its gate on the first
change after midnight UTC, so it stops sending change notices for types the
principal can no longer read.

### This is a hard requirement with content states

The tolerance above holds only while the worst case is over-granting inside a
trusted group. It stops holding when the same policy also grants read on a
**non-default world**, which is the content-states feature described in the
[Schema Reference](schema.md#content-states-and-worlds). There, an
ungated membership relation is no longer a role-management weakness. It is a
working mechanism for reading unpublished content, because a principal who can
write one membership edge can assign themselves a role that reads the draft
world.

A policy that grants read on a non-default world while leaving a
self-promotion path open is therefore **refused at load**, with an error that
names the fix. It does not boot with a warning. Two shapes trigger the refusal:

1. The membership relation is ungated, and an assignment confers a role that
   can escalate.
2. **Any** role relation is ungated while conferring a role that can escalate,
   even when the membership relation itself is gated. Without this second arm,
   an attacker writes one ungated edge to gain a role holding the gating
   permission, then writes the membership edge.

"Can escalate" means the role grants a write verb, holds a permission, **or
holds a non-default world read grant**. The last term is why a read-only role
counts here but not in the warning above. Normally, granting yourself read
access is a visibility choice rather than an escalation, but a role that can
read `world:editorial` is exactly the thing worth stealing once worlds exist.

The second arm is deliberately broader than strictly necessary. It refuses some
policies whose ungated relation could not actually reach the membership gate.
Those policies already carry a high-severity `rela acl audit` finding, and the
fix is the same single `requires_permission` line. For a check whose failure
mode is leaked unpublished content, refusing too much is the right direction.

Deployments that do not use worlds are unaffected and keep the warn-and-boot
behaviour. Gating the membership relation now costs one `requires_permission`
line and makes the change a no-op for you when you adopt worlds later.

The companion section in the [Security model for rela-server](server-security.md)
guide carries the same guidance with more context on the broader threat model.

### Scoping a grant to a content state

Both reads and writes may name a face:

```yaml
roles:
  reader:
    read: [policy@published]     # the published face, and no other
  publisher:
    update: [policy@published]   # may write the published face
```

A face-scoped read grant gates **every** read path: the entity list, the
single-entity read, `?include=` neighbours, views, and search alike. A denied
face produces the same not-found response as a face that does not exist, so a
grant cannot be used to discover which faces an entity has.

The gate judges each face on its own. For a conferred role, a face is readable
only through a relation whose grant names that face. When a request reads an
entity by its bare id, the gate first removes the faces the principal may not
read, and the world then picks among the rest. A principal whose grant denies
the face the world prefers is served the next readable face in the world's
chain. The single-entity read, lists, `?include=` neighbours, the links in a
response and search all resolve an entity this way, so they agree. An entity
with no readable face is absent everywhere. Views that traverse from an entry
still drop a neighbour whose preferred face is denied; they will switch to the
same rule in a later release.

**The default differs between reads and writes, deliberately.**

| Grant | Covers |
| --- | --- |
| `read: [policy]` | **every** face |
| `read: [policy@published]` | that face only |
| `read: ["*"]` | every type, every face |
| `update: [policy]` | on a faced type, **nothing** — see below |
| `update: [policy@published]` | that face only |
| `update: ["*"]` | every type, unnamed state only |

A bare read grant covering every face is not laxness. A world never serves the
unnamed state when its chain names a face, so a bare read grant narrowed to
that state would read **nothing** under any world. That is a total outage
rather than a narrowing. Writes have no such interaction: they address a face
by id and never pass through a world.

The practical consequence is that adding `faces:` to a live type does not
silently tighten existing read grants. If you need a role kept away from
drafts, name the face it may read.

#### A write grant on a faced type must name the face

A write grant matches the face **as stored**, and a type that declares `faces:`
stores every row under a face name. Nothing is stored at the bare coordinate.
Given this type:

```yaml
policy:
  faces: {draft: {}, published: {}}
```

`POL-1@draft` and `POL-1@published` are the only rows that exist. The grants
therefore behave as follows:

| Grant | Result |
| --- | --- |
| `update: [policy]` | **load error**: the grant would match nothing |
| `update: [policy@draft]` | reaches the draft face; this is the correct grant |

Name every face the role may write:

```yaml
editor:
  update: [policy@draft]
```

A bare type in `create`, `update` or `delete` that declares `faces:` is refused
when `acl.yaml` loads. The server, every CLI command, `rela acl audit` and the
docs builder refuse to start, and the error names the role, the verb, the grant
and what to write instead:

```text
acl: roles.editor.update: "policy" names a type that declares faces; a write
grant must name the face: "policy@draft", "policy@published"
```

A write grant on a faced type must also use the canonical type name, not an
alias. Grant matching compares type names as written, so `update: [pol@draft]`
for a type `policy` with alias `pol` would grant nothing. It is refused, and the
error names `policy@draft` instead.

Every offending grant is reported at once. Read grants are not affected: a bare
`read: [policy]` covers every face.

Note that `*` is a wildcard over **types**, never over faces. `update: ["*"]`
grants each type's unnamed state, so it reaches faceless types only. It names no
type, so it is not refused. A role that must write a faced type needs that
type's faces listed explicitly, even if it already holds the wildcard. When a
refused grant sits in a list that also holds `*`, the error adds a note saying
so. This is deliberate: the alternative would mean every existing admin grant
silently acquiring authority over `published` the moment a type declared its
first face.

#### Users, groups and role relations must be faceless

The resolver maps a principal to one user entity and walks relations between
entity ids to find groups and local roles. Faces would break both. A faced user
type lets two faces of one id carry different identity values, and a faced
group lets an unpublished face confer a role. So these are load errors:

- `user_entity_type` names a type that declares `faces:`.
- The membership relation (`membership_relation`, default `member-of`)
  connects a type that declares `faces:`, as member or as group.
- A `role_relations` entry with `confers:` has a faced source type. The source
  is the role holder, a user or a group.
- The membership relation, a `role_relations` entry with `confers:`, or an
  `inherit_roles_through` relation is declared `scope: content`. These edges
  attach to the entity, not to one face.

The resource a role is conferred on may declare faces. An `owns` relation from
`person` to `policy` confers its role on the whole policy, and the role's
face-named write grants decide which faces it may write. A relation the schema
does not declare is not checked, since it can hold no edges.

#### Whole-entity writes never consult a hidden face

A few writes concern the whole entity rather than one face. Each is decided
from grants and from the faces the caller can read, and never from the faces
the entity happens to store. A decision that read the stored faces would
answer differently when a face hidden from the caller existed, and so reveal
it. The error text names no face for the same reason. Two exceptions are
known: a whole-entity delete still needs the grant on every face, and the
records owner gate compares the stored faces with the
readable ones (see "Records" and "What still leaks").

**Renaming.** A rename changes the id of every face, hidden ones included. It
is granted for the whole entity by a `rename:` grant on the type:

```yaml
editor:
  read: [policy]
  rename: [policy]        # or ["*"] for every type
```

Face grants do not grant a rename, even on every face. A face-qualified rename
grant is refused when `acl.yaml` loads:

```text
roles.editor: rename: "policy@draft" names the face "draft"; a rename moves
every face of an entity, so a rename grant names the type alone: "policy"
```

An alias in `rename:` is refused too, and the error names the canonical type.
`rename:` must be covered by a read grant on the type, as `update:` is. On a
faceless type, `update:` still grants a rename as well.

Global roles count, and so do local roles. A local role is conferred through a
`role_relations` entry, which must be identity-scoped (see below), so it
belongs to the whole entity and may grant a rename of it. A client ceiling
narrows `rename:` as it narrows `update:`.

**Converting.** A type conversion changes the entity type and id prefix, so it
uses its own `convert:` grant. Grant it on the source type:

```yaml
editor:
  read: [note]
  convert: [note]
```

The conversion definition must allow the source and destination pair.
`convert:` is checked against the source entity type and does not imply
`rename:` or `update:`. As with rename, the caller must be able to read the
source entity.

A client ceiling bounds a conversion on both ends. On the source type it must
permit `update` and `delete`, because the source stops existing as that type.
On the destination type it must permit `create`, because the conversion creates
an entity of that type. A ceiling that withholds any of these withholds the
conversion, so `convert:` cannot be used to get around it.

A caller with the grant who can read no face of the entity gets the same
not-found response as for an entity that does not exist. Without the grant the
answer is a `403` that names the type, whatever faces exist.

**Converting a task item.** A
[task-item conversion](schema.md#declaring-task-item-conversions) has no
grant of its own. It creates an entity and a relation, so it needs exactly what
doing both by hand needs: `create` on the target type, the relation's `create`,
and any relation `when:` rule. It also needs `update` on the source, because it
is offered as an edit of the source body. That last check keeps the button off
read-only pages; it adds no protection, since the other rights reach the same
result by hand. The recipe's `{{source.<property>}}` values must be readable by
the caller, and a field filled from the item text passes the field write gate.

**Identity-scoped relations.** An identity-scoped relation from a faced entity
belongs to the whole entity. Writing one needs the verb on every face the type
**declares**, whether or not this entity stores it. A `relation_grants:`
permission is the alternative, as for any relation. The data-entry `linkable`
flag asks the same question.

An affordance relation grant must allow the write on every declared face too.
A face the caller can read is judged on its row, so its `when:` is evaluated.
A face the caller cannot read is judged on the policy alone: only a grant
without `when:` allows it, because a `when:` could deny on content the caller
cannot see. This applies whether or not the entity stores that face, so the
answer never reveals a hidden face. A face the caller is granted read on
without conditions, and that is not stored, needs no judgement.

A `when:` that uses `has_relation` or `count_relations` counts, on each face
row, the identity-scoped edges plus that face's content-scoped edges. So a
content-scoped edge on the draft alone lets the draft pass and the published
face deny, and the identity-scoped link is refused. A bound such as
`count_relations(entity, 'x') < 3` on a content-scoped relation caps each
face, not the entity: every face may hold up to that many such edges.

A relation write that names an entity the caller cannot read, or a face of it
the caller cannot read, is refused as if the entity did not exist: `422
target_not_found`. This holds for both ends of the edge.

**Deleting a face.** Deleting a face deletes the entity when no other face the
caller can read remains. The delete is then checked as an entity delete: it
needs `cascade` when the entity has relations, and each identity-scoped and
incoming edge must be deletable. If a face the caller cannot read still exists,
rela keeps the entity, that face and those edges, and deletes only the named
face and its own edges. It never deletes a hidden face or an edge tailed at
one, and the caller gets the same answer in both cases. A bare-id delete of a
faced entity is refused with `face_required`.

#### World grants select a lens

A `world:` grant does **not** keep a role away from a face. It scopes which
worlds a caller may select with `?world=`, not which faces they may read. A
caller who omits `?world=` reads the default world, which applies no
resolution — but every face remains reachable there by addressing it directly
as `POL-1@draft`, so only a face grant stands between that caller and a
draft.

A caller who omits `?world=` may still be in a world. `default_world:` in
`schema.yaml` sets the world a bare request lands in, and the server
applies it to the API and the web app alike. It is still not a gate. It selects
a face, and the `world:` grant is re-checked for it exactly as for an explicit
`?world=`, so pointing the default at a world a role may not read yields that
world's ordinary empty result, never an escalation.

## Auditing your policy with `rela acl audit`

To keep your policy correct and hardened, run `rela acl audit` after
every change to `acl.yaml`. It catches the mistakes that don't fail
boot: a typo'd entity type that silently grants nothing, an un-gated
membership relation that opens a self-promotion path, a write grant on
the `everyone` role that hands capabilities to anonymous callers.
Boot-time validation (`Policy.Validate`) deliberately stays a narrow
*structural* gate — it rejects malformed policies but does not hunt for
these foot-guns; the audit is the tool that does.

The audit reports severity-ranked findings across two tiers:

- **Pure-policy** — escalation foot-guns (un-gated membership relation
  or role-relation conferring a privileged role; a privileged
  `everyone` role) and dead/inert config (assignments or `confers`
  naming an undeclared role, a `requires_permission` no role grants,
  dead permissions, wildcard write sprawl).
- **Schema cross-check** — grants, `membership_relation`,
  `role_relations`, `inherit_roles_through`, `user_entity_type`, field,
  and option references that the schema doesn't declare (silent drift).
  This includes the content-state grant forms: a `read: [world:X]` grant
  naming a world no `worlds:` block declares, and a `type@face` write
  grant naming a content state the type doesn't declare. Both fail
  *closed* at runtime — the grant simply matches nothing — so without
  the audit the only symptom is a denial nobody can explain.

```console
$ rela acl audit
⚠ ACL audit: 2 finding(s)
  [critical] role "everyone" ... grants write or permissions ...
      fix: remove write/permission grants from the everyone role ...
  [high] membership relation "member-of" confers group roles ... not gated ...
      fix: add role_relations.member-of.requires_permission ...
```

The audit is **advisory** — with no flag it prints findings and always
exits zero. For CI, gate the exit code on a severity threshold with
`--fail-on`:

```bash
rela acl audit --fail-on=high     # non-zero if any critical/high finding
rela acl audit --fail-on=medium   # also fail on medium
rela acl audit --fail-on=any      # fail on any problem finding
rela acl audit --exit-code        # alias for --fail-on=high
```

A finding **below** the threshold never changes the exit code — so
`--fail-on=high` lets a medium "wildcard write" nudge through without
breaking the build, while `--fail-on=any` is the strictest gate.
Findings are always printed regardless of the threshold. The findings
about labeled data (`C*` rules, from `classification.yaml`) never count
toward it; see [Data Classification](classification.md#rela-acl-audit).

**For a production deployment, gate CI on `--fail-on=any`** and keep
the policy clean — the medium/low findings (wildcard sprawl, dead
permissions, drift) are exactly the slow rot you want to catch before
it hides a real hole. Loosen to `--fail-on=high` only if you have a
deliberate, reviewed reason to tolerate the lower-severity findings.

An `info` finding is a fact, not a problem, and no `--fail-on` threshold
counts it. The audit reports one for each `role_relations:` entry with a
`when:` condition, so a reviewer sees which access expires.
It also reports one for each role that can write a property which a
conditional `read:`, `update:` or `delete:` entry compares. A role that may
write it only under a `when:` is reported too. Rows without a value for such
a property are a `low` finding, because no conditional entry covers them.

Use `-o json` for machine-readable output. A clean, well-gated policy
reports no findings and exits zero.

## Resolving the principal by property (`principal_property`)

When `user_entity_type` + `principal_property` are set, the resolver
maps the raw authenticated identifier to a user entity by looking it up
against that property (see GUIDE-acl-overview). Because the property is
used as an **identity key**, a duplicate value is a security ambiguity,
not just a data-quality issue — two `persoon` records with the same
`email` would make "who is this principal?" unanswerable.

Two layers keep that from happening:

1. **The property must be declared `unique: true`** on the
   `user_entity_type` in the schema. Boot fails if
   `principal_property` names a property that does not exist or is not
   unique. `unique: true` is a general schema constraint: no two
   entities of the same type may carry the same non-empty value for that
   property. It is enforced at write time — a create or update that would
   introduce a duplicate is rejected as a validation error (422). Empty
   values are exempt (a property is unique among the entities that set
   it).

2. **The resolver refuses to guess through a duplicate.** If, despite the
   constraint, more than one entity matches (e.g. data predating the
   constraint), the resolver keeps the raw principal, logs a warning, and
   grants only what the raw string is assigned — it never silently picks
   one of the duplicates.

**Enforcement rigor by backend.** The application-level uniqueness check
reads the existing entities of the type and then writes — two separate
operations with no lock held across them. On the single-writer backends
(fsstore, memstore) that is race-free enough. Under concurrent writers,
though, two racing writes with the same value could both pass the check
and both commit, leaving a duplicate.

On **PostgreSQL** this window is closed automatically: rela maintains a
partial unique index for every `unique: true` property (see
[Derived schema](postgres-backend.md#derived-schema-unique-constraints)
in the PostgreSQL backend guide), so a colliding write fails atomically in
the database and surfaces as the same conflict the write path already
reports. You do not add this index by hand — rela creates and maintains it
from the schema. (If existing rows already contain duplicate values when
you add `unique: true`, the index cannot be built; rela warns and leaves it
unenforced until you clean up the duplicates — run `rela db reconcile
--dry-run` to see what is blocking it.)

This matters most for `unmatched_principal: provision`
([below](#unknown-verified-identities-unmatched_principal)), which creates a
stub user keyed on `principal_property`: the database index is what
guarantees two servers provisioning the same subject at once produce exactly
one user rather than a permanently ambiguous pair. On fsstore/memstore, which
have no such index, keep provisioning to a single writer.

**Two operator notes for `principal_property`:**

- **Case sensitivity.** The lookup and the uniqueness check are exact
  byte comparisons. If your auth proxy emits `JV@x.com` but the persoon
  stores `jv@x.com`, the lookup finds no match and the request silently
  falls back to the raw principal (losing grants, never gaining them).
  Normalise the property value on write (or configure the proxy to emit
  a canonical form) — rela does not case-fold.

- **Resolution is data-entry-only.** The `principal_property` lookup is
  wired into the `/api/` data-entry path only. Writes via the CLI, MCP,
  scheduler, or desktop entry points authorize against the raw stamped
  principal and are NOT resolved to a `persoon`. A grant keyed on the
  resolved entity ID therefore applies to data-entry writes but not to
  the same person's CLI/MCP writes (which fall back to whatever the raw
  identifier is assigned — typically `everyone` only). This is
  fail-closed. Don't assume one `acl.yaml` grants the same authority on
  every transport.

- **The Halyard UI is a data-entry path with its own tool.** Requests under
  `/api/halyard/`, and the API calls the Halyard UI makes for them, pass the
  same `/api/` identity edge, so the `principal_property` lookup applies.
  Their principal carries the tool `halyard` instead of `data-entry`, and the
  audit log records that tool on every write they make.

## Unknown verified identities (`unmatched_principal`)

When a **verified** JWT principal's subject resolves to no
`user_entity_type` entity (the `principal_property` lookup found no
match), rela must decide what an identity it trusts but does not *know*
may do. The `unmatched_principal` key chooses:

```yaml
user_entity_type: persoon
principal_property: sub
unmatched_principal: reject   # anonymous (default) | reject | provision
```

- **`anonymous`** (default, and the behavior when the key is absent): the
  request proceeds. The principal keeps any roles its verified assertion
  grants (see `asserted_role_assignments`), but has no resolved entity, so
  local roles, ancestry, and `principal_property` grants do not apply. This
  is the SSO-newcomer case — a user provisioned in the IdP but not yet in
  the graph can still act on their asserted roles.
- **`reject`**: a graph-is-authority posture. The entity graph is the
  authority on who may mutate, so an unknown verified identity's **writes**
  are denied (403). This includes an elevated data-entry action update
  (see [Elevated data-entry actions](#elevated-data-entry-actions)): the
  identity cannot use an action's `permission:` to write either. Its
  **reads** are unaffected — it still sees what its
  asserted roles allow. Blocking reads too is a larger, separate choice and
  is not what this does.
- **`provision`**: lazy creation of a stub user entity. On the unmatched
  principal's **first authorized write** (never a GET), rela creates a
  minimal `user_entity_type` entity keyed on `principal_property = sub`,
  then the triggering write proceeds as that newly-created identity. The
  stub carries the verified `email`, `org_id`, and `org_slug` claims *only
  when the user type declares those properties* (otherwise they are
  dropped). The create is performed and audited under the built-in
  `system:provisioner` identity — see the operator-responsibility notes
  below.

  The web app also provisions when it opens. `GET /api/v1/_me` answers
  `"provisionable": true` for such a principal, and the web app then sends
  `POST /api/v1/_me`, which runs the same provisioning and answers with the
  new person. A member who has only looked around is then listed among the
  people too, and not only after a first change. The POST is a write like
  any other: a read-only workspace refuses it, and a GET never provisions.

Load-bearing details:

- **Scope is the verified-JWT data-entry write path only.** `reject`
  keys on the fact that identity came from the fail-closed JWT gate AND
  resolved to no entity. A `--principal-header` deployment, and the
  CLI/MCP/scheduler entry points, are never subject to it — their
  principals legitimately don't resolve to a `persoon` either, and a
  blanket rule would wrongly deny them. It gates writes: CRUD and
  Lua-action writes go through the write-authorization point, and an
  elevated action update, which skips the role grants, goes through the
  same pre-role checks. Reads and non-`/api/` paths are untouched.
- **`reject` and `provision` require the lookup.** Both need
  `user_entity_type` + `principal_property` set — otherwise "unmatched"
  has no meaning (with the lookup disabled the resolver returns no-match
  for *every* request, so every principal would look unmatched and be
  rejected). Setting `reject` without them is a **load error**, not a
  runtime foot-gun.
- **`reject` also needs a wired JWT gate.** It keys on identity having
  come from the fail-closed JWT gate, so a deployment that sets `reject`
  without wiring one gets a key with **no effect** — unmatched principals
  are treated as `anonymous`, exactly as before the key was added. This
  cannot be a load error like the lookup requirement above, because
  `acl.yaml` cannot see server wiring; rela logs a warning at startup
  instead, naming which of the two conditions is missing. If you
  configured `reject` and writes are still going through, check that
  warning first.
- **`provision` additionally requires the `system:provisioner` grant.**
  The stub create is ACL-authorized like any other write, so the policy
  must grant `system:provisioner` `create` on the `user_entity_type`. The
  `acl-provisioner-grant` migration injects exactly this grant (a
  `create`-only role bound to `system:provisioner`) the same way the
  scheduler grant works — run your migrations (`rela db migrate`, or the
  migration runs on first store open) or add the grant by hand. A
  `provision` policy **without** that grant is a **load error**, so a
  misconfiguration fails at startup, not at the first unmatched request.
- **`system:` identities cannot be asserted from a request.** Both
  `system:provisioner` and `system:scheduler` are grantable assignment
  keys, and the ACL matches a principal by raw username with no notion of
  where it came from. The boundary check lives at the API instead: a
  `system:`-prefixed username arriving via `--principal-header`,
  `$RELA_DEV_USER`, or a *validly signed* JWT `sub` is refused and
  logged, so neither grant can be borrowed by a web or MCP caller. See
  "Reserved `system:` identities" in [GUIDE-server-security]. This is also
  why a forged subject can never be provisioned into a stub's
  `principal_property`.
- **`integration:` identities are reserved too.** Connector scripts run as
  `integration:<name>` and hold the connector's write grants and
  `tag:sync`. A request naming one is refused at the same boundary, so
  those grants can only be used through `run_as` in operator-authored
  config.
- **The provisioned stub is bare — identity, not authority.** The
  `system:provisioner` role is `create`-only on the user type and nothing
  else, so provisioning gives the principal a graph *identity* but **no
  group membership or local roles**. This is deliberate: the on-create
  cascade authorizes as `system:provisioner`, which cannot author
  relations, so a `created` trigger that adds a `member-of` edge would
  fail. A `created` trigger that only sets *properties* runs fine.
  Group/local-role assignment for a newly-provisioned user is your
  responsibility — via the IdP webhook, a reconciliation job, or an admin.
  The stub is not inert in the meantime: the principal's **asserted roles
  still apply** (see `asserted_role_assignments`), so it is not powerless
  while it waits for group assignment.
- **On a filesystem/memory backend, provisioning is unique within one
  process.** `principal_property` uniqueness is enforced by the store's
  transaction on fs/mem, which is a lock inside one process. Two processes
  (or the IdP webhook in another process racing a lazy provision) can in
  principle create two stubs for one subject. Within a process the loser
  sees the unique violation and re-resolves the existing stub. A PostgreSQL
  backend closes the cross-process gap with a real unique constraint. If two stubs ever do collide, resolution for that
  subject becomes ambiguous until an operator merges them.
- **The 403 discloses only that the identity is unmatched.** Like every
  ACL denial on the data-entry write path, the body carries a
  `rule_kind`/`rule_id` and a `detail` (here, `unmatched-principal` — "verified principal
  resolves to no user entity") so the SPA's affordance contract stays
  uniform. It does **not** reveal anything the caller doesn't already
  know: an unmatched principal knows it has no entity. It does not
  distinguish "no IdP account" from "no graph entity," and it exposes no
  policy detail beyond the rule that fired.

## Roles from a verified assertion (`asserted_role_assignments`)

`asserted_role_assignments` maps a `roles` claim from a signed identity
assertion to a policy role (see GUIDE-acl-overview for the mechanics).
Three properties are load-bearing.

**The trust boundary is the signature, and it is enforced structurally.**
`internal/acl` verifies nothing — it trusts the `Principal` absolutely.
A role reaching it from an unverified source would therefore be a
complete authorization bypass, not a degradation. The assertion claims
live in *unexported* fields on `principal.Principal`, populated only by
`principal.Verified`/`VerifiedFrom`. Request paths call them only in the
JWT resolver, after signature verification; the other callers mint
identities rela builds itself, such as a scheduler `for_each` child that
carries roles a verified webhook stored (see "Stored asserted roles"
below). No composite literal anywhere in the tree can forge a role; the
compiler enforces this rather than a reviewer remembering to.

Consequence for operators: **never introduce a header that is trusted as
a role source.** Trusting `X-Asserted-Roles` the way `X-Forwarded-User`
is trusted under `--principal-header` would hand role selection to
anyone who can reach the server. The header path deliberately cannot
carry roles at all.

**The claim → role indirection is the second control.** A claim value
never becomes a role name; it only ever selects an entry the operator
authored. An attacker who influences role names in the IdP still cannot
name a rela role the operator has not mapped. Keep the mapping minimal
and review it like any other grant — `rela acl audit` flags a claim that
maps to a privileged role.

**Revocation lags by one assertion lifetime.** rela re-checks nothing
between requests: an assertion stays valid until its `exp`, so a role
revoked in the IdP keeps working in rela until the token expires. The
window is the proxy's assertion lifetime, typically a few minutes. rela has
no revocation channel — there is nothing to "push" a revocation to. If
your incident response depends on cutting access faster than the token
lifetime, you must restart or otherwise intervene at the proxy; do not
assume revoking in the IdP takes effect immediately downstream. Event
streams follow the same bound: the server ends a stream when the assertion
that opened it expires.

### Stored asserted roles (background jobs)

A scheduler `for_each` child runs as a user but carries no assertion. The
IdP webhook receiver (`POST /webhooks/idp`) can therefore store the IdP role
names of a user, and the child then holds the rela roles they map to.

- **Who writes.** Only the webhook receiver can store roles, after it
  verified the webhook signature. A delete or rename of the bound entity, and
  `rela acl forget-idp-roles`, can only erase them (see "Erased with the
  person" below). The receiver's action returns `asserted_roles = { ... }`, and the
  receiver stores that list for the subject (`user_id`) of the verified
  webhook. The script cannot name another subject. An empty list clears the
  subject. An action that reports an error (`message_type = "error"`, with or
  without `asserted_roles`) leaves the stored roles unchanged and makes the
  receiver answer 502, so the IdP retries and a revocation is not lost. Any
  other action that returns `asserted_roles` fails with a 500, so the key is
  never silently dropped.
- **What is stored.** IdP role names, not rela roles. They pass through
  `asserted_role_assignments` at the point of use, so the second control
  above still holds.
- **Where.** Runtime state outside the graph: one document in the state
  store, rewritten under a lock. On postgres that is the tenant's state table
  with an advisory lock, shared by every process. On sqlite it is the state
  table in `.rela/rela.db`. On the file store it is `idp-roles.json` in the
  cache directory with lock files. No entity write stores roles in it; a
  delete or rename of the bound entity through the entity manager only
  erases its record. Without a
  cache directory the roles are kept in process memory and a warning is
  logged. Each store or clear writes an `idp-roles-set` audit record that
  names the bound entity and the role count, never the IdP subject or the
  role names.
- **Bound to one entity.** When it stores roles, the receiver resolves the
  subject to the one user entity whose `principal_property` equals it (or
  the user entity with that id when no `principal_property` is set), and the
  record names that entity. A subject that resolves to no entity, or to
  several, has its record cleared. A reader applies the roles only to the
  entity the record names, and only while that entity alone holds the
  subject. So a user who edits a person entity's `principal_property` value
  to someone else's subject gains nothing until a new verified webhook
  binds the roles again. Keep `principal_property` writable by
  administrators only all the same: the next webhook for that subject would
  bind to whoever holds it.
- **Erased with the person.** Deleting the bound user entity, or renaming
  it, through the entity manager removes its record. A writer that goes to
  the store directly (see "Writes need read access to the row") does not,
  and a failed erase is logged, not returned. A leftover record grants
  nothing unless that entity id is issued again, and it stays until the
  next webhook for the subject or `rela acl forget-idp-roles`. For an
  erasure request about a person,
  `rela acl forget-idp-roles <entity-id>` removes the records bound to that
  entity, also when the entity was already deleted. Both write an
  `idp-roles-set` audit record with `roles=0`.
- **Ordered per subject.** The receiver holds a per-subject lock from before
  its action fetches the roles until it stored them. Two deliveries for one
  user therefore store in fetch order, and a slow older fetch cannot undo a
  revocation.
- **Who reads.** A `for_each` child, keyed by the user entity's
  `principal_property` value (or its id when none is set), reads the roles
  when it starts. `rela.principals_with_role(role)` lists the holders for a
  script. JWT requests, the CLI, stdio MCP and `--principal-header`
  requests do not use stored roles.

**Revocation depends on webhook delivery.** A stored role lasts until the
next webhook for that user replaces or clears it, or until the bound entity
is deleted or renamed through the entity manager, or
`rela acl forget-idp-roles` erases it. If the IdP does not send a
webhook when a role is removed, or delivery fails for good, the role stays.
Stored roles do not expire on their own. The store is keyed by subject, not
by org, so with several orgs the last webhook wins, and the receiver does not
check the webhook's org. Give each deployment its own `-webhook-audience`
value, so a webhook signed for one deployment cannot be replayed to another.

### `org_id` is recorded, not enforced

A verified assertion's `org_id` / `org_slug` are stamped on the
principal and appear in the audit log. **Nothing in `internal/acl`
evaluates them.**

Read that literally before designing around it: a principal in org A
holding a role sees **every entity that role grants, in every org**.
There is no tenant isolation. The org in your audit log records which
tenant a request *came from*; it does not constrain what that request
could reach.

This is a deliberate scope decision, not an oversight — ACL evaluation
is additive (any role granting the verb allows it), so a cross-cutting
"deny unless org matches" needs its own design rather than a field check
bolted onto the resolver.

Client attenuation is not a counter-example. It narrows, but it does so
by compiling restrictions into plain allowlists at LOAD time, keyed on a
claim whose value set the operator enumerates. Org enforcement cannot
work that way: the comparison is between a claim and a property of the
entity being evaluated, which is a per-row predicate — the thing the
read path deliberately does not have. The absence of org enforcement is
deliberate, not an omission.

**Tenant mode is the exception, and it works below the ACL.** When a
postgres `rela-server` runs with tenant mode on (`-tenant-mode` or
`RELA_TENANT_MODE=1`), the server routes each request by its verified
`org_id` to that org's own store, a schema of its own. The
ACL still does not evaluate `org_id`: a request reaches one tenant's store
and no other, so the roles it holds apply inside that tenant only. A request without a verified org, or
with an org that is not an active tenant in the control table
`rela_control.tenants`, is refused and opens no store. See
GUIDE-postgres-backend, section "Tenant mode".

Without tenant mode, if you need per-tenant separation, model it in the graph:
containment edges plus `inherit_roles_through` scope roles to a subtree
positively, and read-filtering follows for free. That works only if no
role grants a broad wildcard read — a global `read: ["*"]` defeats any
org scoping, in this design or any other.

## Client attenuation (`client_baselines` / `scope_grants`)

Client attenuation restricts a client BELOW the user it acts as (see
GUIDE-acl-overview for the mechanics). Four properties are load-bearing.

**Same trust boundary as asserted roles, and for the same reason.**
`principal_type` and `scope` live in unexported fields on
`principal.Principal`, populated only through `principal.Verified` /
`VerifiedFrom` after signature verification. Never introduce a header
trusted as a `principal_type` source.

The direction of harm is inverted from a role, which is worth stating
explicitly because it is easy to reason about backwards: forging a role
*adds* access, while forging a `principal_type` selects a ceiling and
therefore *removes* it. The dangerous manipulation here is not injecting
a claim but **dropping** one — a principal whose `principal_type` is
lost matches no baseline and is unrestricted. That is why every re-stamp
of a Principal must carry the claims forward, and why the audit log
records them.

**A ceiling only ever narrows.** `effective = user_grants ∩ (baseline ∪
scopes)`. Nothing an operator writes in `client_baselines` or
`scope_grants` can grant capability the acting user lacks, so a mistake
in one of these blocks fails toward *less* access. The one exception to
that comfort is a ceiling that silently matches nothing — see the audit
rules below.

**This does not contradict the additive model.** Restrictions are
compiled at LOAD time into ordinary allowlists: `redact: {person:
[salary]}` becomes "the permitted field set for person, minus salary",
and the runtime evaluator sees a plain allowlist exactly as before. No
denial primitive exists at evaluation time, and none should be added —
`ReadQuery` compiles to a `store.GraphQuery` pushed down into SQL, so a
runtime deny would have to become a SQL predicate in every backend.

**An inert ceiling is the failure mode to watch.** A wrong *grant*
denies something and someone reports it. A wrong *restriction* just
fails to restrict, and nobody files a bug about access they still have.
`rela acl audit` therefore reports:

- `A11-inert-client-baseline` — a baseline that narrows nothing.
- `A13-baseline-matches-nothing` — an empty `applies_to`.
- `A12-scope-reopens-nothing` — a scope re-opening what no baseline
  closed (it appears to work, which is exactly the trap).
- `B8` / `B9` — a ceiling naming an entity type or field the schema
  does not declare. A typo in a *denial* is worse than in a grant: it
  silently fails to protect.
- `A15-webhook-uncapped` — `app.yaml` declares webhooks and no
  baseline lists `webhook` in `applies_to`, so every hook has its role's
  full access. A15 and A11 together cover the webhook case: A15 reports a
  missing baseline, A11 reports one that narrows nothing. A project with
  webhooks and no `webhook` baseline gets this finding after an upgrade,
  so `rela acl audit --fail-on=medium` fails in CI until the baseline is
  added.

**`relation_writes:` opens one path past the ceiling, and only one.** It
lists relation types whose edges pass the ceiling whatever their source
type. It adds no denial and grants nothing. When the ceiling closes the
verb on the source type, a listed edge is allowed only by its
`relation_grants:` permission, which the ceiling's permission axis still
narrows. The source-type grant path checks the ceiling again, so the list
never widens what a role's grant on the source type allows. When the
ceiling leaves that verb open, the edge is decided as without the key. Load checks keep
it from becoming a way to gain a role or to load inert: a relation that
confers a role in any way (`role_relations:` gated or not, the membership
relation, `inherit_roles_through:`) is refused; every entry needs a
`relation_grants:` entry; and a wildcard or a face is refused. Deleting an
entity the client may delete also deletes its listed edges, including
edges whose source the client cannot read, as any entity delete does. An
edge that belongs to one face still needs the ceiling's `update` on the
source type. An unresolved source type never takes the opening. See
GUIDE-acl-overview.

Run `rela acl map --principal <user> --as <type>` to see what a client
actually gets, rather than inferring it from the policy file. For a
webhook, run `rela acl map --webhook <id>`; see
[Webhooks](webhooks.md#acl).

### `deny_worlds` selects a lens; it does not guard content

A ceiling may restrict which worlds a client may select:

```yaml
client_baselines:
  apps:
    applies_to: [app]
    deny_worlds: [editorial]     # this client may not select ?world=editorial
```

**Read this as hiding a menu option, not as protecting data.** A world is a
lens. It decides which *face* of each entity a caller is served, and the
confidentiality decision is made one level down, on the face itself.
`read: [policy@published]` compiles to a face predicate pushed into the query,
and that predicate is what keeps a reader away from the draft. The ACL package
cannot resolve a world at all: it emits a world-free query, and the layer above
stamps the world onto it.

`deny_worlds` therefore stops a client from picking a lens that makes no sense
for it. It is not the thing standing between that client and the data, and
nothing should be built as if it were. If you need a client kept away from
content, say so with the grants: name the faces in `read:`, or use
`deny_read`. Those run on every request path.

**`deny_worlds` cannot name the default world.** The default world is the
schema's `default_world:`, which a schema with more than one world must set;
with one world it is that world, and with none the generated `default`. Requests that name no world read in it, and so do
the CLI, MCP, scripts and scheduled tasks. A ceiling that denied it would deny
every read on those surfaces, so naming it in `deny_worlds` is a load error. A
`worlds:` allowlist need not list it either: a ceiling narrows only the worlds
it names. To keep a client away from content, name the faces in `read:` or use
`deny_read`.

### Proposal mode (`writes: propose`)

A client in **proposal mode** reads as before but changes nothing in rela.
Every write is refused with a message that names the mode.

```yaml
client_baselines:
  agents:
    applies_to: [agent]
    writes: propose      # live (the default) or propose
```

A remote MCP client in proposal mode stores its writes as a changeset that a
person can review. See [Changesets](#changesets) for what a changeset holds.

- **No scope lifts it.** `writes:` is not accepted in `scope_grants`, so a
  token cannot return a client to live writes.
- **It covers every write**, not only entities and relations: comments,
  attachments, channels, piles, leases, records, flow steps, actions and
  version tags. Scripts that the client starts are in proposal mode too, and
  so are `rela.bypass_acl` and copies that a guard permission allows.
- **It does not cover what leaves rela.** A script with the `http`, `mail`,
  `ai` or `tokens` capability still uses it. `rela.oauth` can refresh or clear
  the stored token. A document with a `command:` still runs that command when
  it is opened, and rela stores the output in its document cache.
- **`http` is stricter.** It refuses loopback and private addresses, so a
  script cannot write through rela's own local port. Addresses that the
  operator opened with `-lua-http-allow` stay open. It ignores the
  `HTTP_PROXY` and `HTTPS_PROXY` variables. A script can still reach rela's
  public address. Cap webhooks with a `webhook` baseline, because a webhook
  needs no token.
- **It needs a verified principal type.** A baseline matches the type in a
  verified JWT. A caller whose token has no `principal_type` claim, or a type
  that no baseline lists, writes live. So does every caller of a server without
  the JWT gate; `rela-server` warns about that case at startup.
- **Provision the users first.** Creating a user entity on first login is a
  write, so it does not happen in proposal mode.
- Each refusal adds one `denied-write` row to the audit log with
  `rule_kind=write-mode`.

The other ways into rela have their own switch: `rela mcp --propose` for stdio
MCP, and `writes: propose` on a task in `schedules.yaml`.

`rela acl map --principal <user> --as <type>` prints the mode. `rela acl audit`
lists, as facts and not as problems:

- `A17-baseline-proposes`: the clients that are in proposal mode.
- `A18-proposing-task`: the scheduled tasks that propose, and whether they may
  still use `http`, `mail` or `ai`.

An unknown key in a client baseline or a scope grant is a load error. A
misspelled restriction would otherwise restrict nothing.

### Not a substitute for gating the client itself

stdio MCP has no authentication, so no verified claim exists to key a
baseline on, and its read path does not route through the ACL read
gate: it runs with the operator's own access. The remote endpoint
(`rela-server -mcp`) is gated. Client attenuation makes the *policy*
expressible; it does not by itself restrict a locally-launched
`rela mcp`.

## Abstract type names expand at load

An abstract schema type stores no entities, so a grant on its name would
match nothing. rela rewrites every abstract name in `acl.yaml` into its
variants when the policy loads, before the evaluator is built. Like the
ceiling compilation, this happens once at load and adds no runtime check.

The expansion never widens what a policy hides:

- Every type list expands, including each `deny_*` list, so a deny on the
  abstract name denies every variant.
- A ceiling's `redact:` on the abstract type applies to every variant, even
  one with its own `visible:` list. The redacted fields are removed from
  that list.
- For every other per-type map, a variant's own entry replaces the
  abstract one. The abstract entry's fields never add to it, so a variant
  entry written to keep a field from a role does keep it.

A grant on the abstract name also covers a variant that a later include
adds. Review `acl.yaml` when you add a variant. These rules apply on the read
path too.

## Fail-loud on malformed `acl.yaml`

A malformed `acl.yaml` fails boot. This is intentional: silently
degrading to NopACL (allow-all) on a typo would invert the operator's
intent — they wrote a policy specifically *to* restrict access. The
operator sees a clear error referencing the parse failure and the
file path; they fix the file and restart.

A genuinely absent `acl.yaml` is different: no file means "no access
control intended," and the server boots with `acl.NopACL{}`.
`rela-server` will warn at startup if you also bind non-loopback in
this configuration (no auth + no ACL + reachable from the LAN is
almost never what you want).

## Why `nil Subject` panics

`AuthorizeWrite` panics when its WriteRequest carries a nil Subject.
This is not a security feature per se — it's a programmer-error
guard. A nil Subject in a request means a call site forgot to
construct one, and the safe-looking alternatives (silently allow,
silently deny) both lose information:

- Silently allow → bypasses the ACL entirely at a single buggy site.
- Silently deny → looks like a permission problem when it's a code
  problem; the operator wastes time tweaking the policy.

The panic surfaces the bug at the call site, where it can be fixed,
on the first request that hits it. The httpapi call sites are
exhaustively tested for Subject population so this never reaches
production traffic.

## SSE event stream: per-type gating + audit isolation

The data-entry SSE event stream (`/api/events`, `/api/v1/_events`) is a
**cache-invalidation signal**, not an event log: it tells a connected
browser "entities of type T changed, re-fetch your active views of T."
The re-fetch goes through the already-gated REST endpoints, so the feed
itself needs to carry almost nothing.

**Per-type ACL gating.** Each entity create/update/delete
collapses to a single `entity:changed` frame carrying the entity
**type only** — no id. `handleSSE` gates the type per-connection with
`readGate.ReadQuery(type)`: a connection receives the frame only if its
principal's verdict for that type is not `DenyAll` (AllowAll or a
relation-scoped Query both deliver). The type verdict is resolved once
per connection and cached. A relation write (member-of / role-relation /
containment edge — the types that can change a principal's read scope)
re-derives a **fresh** read gate for the connection. It resolves the
principal again into a new `acl.Identity`, which walks the member-of
closure against the current graph, and opens a new `acl.Request` from
it. A principal who gains or loses a group membership mid-connection
therefore starts or stops receiving a type's nudges without
reconnecting. (An identity holds its membership closure for its
lifetime. Without the re-derive, only the per-entity inbound query
would refresh, not the principal's own group membership.) Both the re-derive and the nudges are coalesced into one
flush window, so a bulk relation import triggers one membership re-walk
per connection, not one per edge.

Why per-type rather than per-id: the wire never carries an entity id,
so the feed cannot be a per-entity existence oracle for entities a
principal cannot read. The only residual is **per-type activity
timing** for types the principal can already read — which they could
equally infer by polling the gated list endpoint's count. A
fully-denied principal receives nothing for that type. (The richer
per-id / opaque-cache-id and snapshot-versioned-ACL designs were
considered and rejected as over-engineered for a staleness signal.)

**Resume tokens carry no count.** Frames carry an `id:`
resume token, and a reconnecting client receives one frame per readable
type that changed since its token. The token is the position in an
in-process change counter, encrypted with AES-GCM under a key made per
process, so a client cannot read how many writes happened between two of its
tokens, including writes to types it cannot see. The change feed behind it
keeps only the last position per entity type, not an event history. As a
result, whether a resume works depends only on whether the token is valid,
never on how many writes happened, and a slow reader never falls behind and
gets a different frame. A write to a hidden type produces no frame and does
not change when frames are sent. A relation write, visible or not, can make
a readable frame arrive earlier, within one 200 ms flush window, because it
starts that window to re-derive the gate. This is a coarse signal that some
relation changed; it names no entity and no type, and the earlier code had it
too. A token is not bound to a principal:
it grants nothing, and every resumed change is gated for the principal of the
new connection, whose read gate is built from current membership.

**Live views reveal what polling the GET would.** A
`live:changed` frame is sent only when the subscribing principal's own
response to a subscribed GET changed. The server finds that out by replaying
the GET as that principal through the production handlers and the same
`attachWorld` and `attachACLRequest` wrappers, so a hidden entity, a redacted
field or a denied world shape the hash exactly as they shape the response.
The frame carries only the client's own key. Checks run on a fixed 500 ms
clock rather than on a window opened by the first change, so a write to a type
the principal cannot read does not move when a frame arrives. The one
exception is overload: a round with more pairs than its cap, or that runs past
its time budget, frames the pairs it skipped without checking them, and any
change starts a round. Under overload, a hidden write can therefore cause a
frame for an unchanged response. That reveals at most that something was
written in that 500 ms tick, never what or where. This holds only while a response is a pure function of the data
the principal may read. For every subscribable shape, the replay is
byte-identical to the real GET.

A list in delta mode (TKT-IA8DA1T) sends the rows of that replay rather
than a key alone. Each row is the redacted row the GET returns, so a hidden
field neither appears nor changes a row's hash. A `remove` names only rows
the same stream sent earlier, so an entity the principal cannot read never
appears in a frame, even when it changes or leaves the list. A delta list
gets no unchecked frame under overload; it is checked on the next tick.

The replay starts from the principal as the transport stamped it, before
`principal_property` resolution, and is resolved again on every replay, so
membership and access changes apply at once. The verified claims (roles,
scopes, organization) are those from when the stream opened. Behind the JWT
gate, the server ends the stream when the assertion that opened it expires, so
those claims are used no longer than the token is valid. The
client reconnects, the proxy supplies a fresh assertion, and the stream resumes
from its last event id; the SPA subscribes its live views again. Without the
JWT gate (trusted header, desktop) there is no expiry, and a stream lasts until
it closes. Subscriptions are bound to the identity that opened
the stream: another identity, or the same one with different claims, cannot
change them.

**The MCP `watch` tool follows the same rules.** It replays
`show_entity`, `list_entities` and `list_relations` as the caller through the
gated reader, and reports only the indices of the caller's own targets whose
result changed. Checks run on a fixed 500 ms clock. Each check opens a fresh
`acl.Request` for the caller, and world grants are checked against it, so a
revoked membership or world grant applies at the next check rather than at
the end of the call. Unlike live views, the check starts from the principal
after `principal_property` resolution: a change to which user entity the
caller maps to applies from the next call. Every check, and so every wait,
ends at the call's timeout; a write the caller cannot read can start a check
but cannot delay the answer past the timeout. `search_entities` cannot be
watched: its ranking uses term statistics over the whole index, hidden
documents included, so a hidden write can reorder visible hits. Polling search
exposes that too; `watch` would turn it into a timed signal. The cursor holds
digests keyed with a per-process secret and bound to the principal, so a
cursor copied from a log cannot be used to test guesses about a result. A
watch runs for at most 50 s on the principal it was authenticated as.

**Audit isolation.** The stream deliberately does NOT carry audit
records, principal identity, or attribution chains. A denied write
produces a `denied-write` audit row server-side (with full attribution)
and **zero** events on the SSE wire. This matters because SSE is a
fan-out channel — putting audit attribution on it would leak the
principal-to-entity topology to anyone connected. With per-type gating
the feed now carries even less (just a type a connection may read).

**Config-error frames go to every connection.** When a hot reload
of `app.yaml` fails its checks, the server keeps the previous config and
sends a `config-error` frame to every connection. The frame is
`{"file": "app.yaml", "error": "<message>"}`. The message is the
validation error. It can name lists, views, forms, actions, documents, script
paths, entity types and properties. The host path of the project directory is
removed before the frame is sent (`publicConfigErrorMessage`). When the file
cannot be read at all, the frame carries only a fixed "cannot read" message,
and the details go to the server log.

The frame is not gated per principal, and not limited to administrators. This
is deliberate. The configuration is not a secret: the schema is served by
`/api/v1/_schema` and the navigation config by `/api/v1/_config`, to every
principal, and the files usually live in a repository. See "Sidebar menu
structure is principal-independent" below, which records this decision. A
config-error frame names the same kind of operator-authored config, so gating
it would protect nothing.

The frame never carries entity content or entity ids from the data. The checks
read only `app.yaml`, the schema and the script files; they never read
the store. The only values a message can quote are ones an operator wrote into
`app.yaml` itself, such as a literal in a `where:` filter.

Regression tests cover the audit invariant and the per-type gating.
Future work that adds new SSE event types must
preserve both; a new audit-aware channel needs a separate broker with
its own per-subscriber gating.

## Deny response shape

A 403 from a denied write carries `rule_kind`, `rule_id`, and a
human-readable reason in `detail` (a problem+json body). It does NOT carry the principal's
attribution chain. This is by design:

- The wire body is what the *requester* sees. Telling them which
  groups they're in and via what edges would reveal organisational
  topology to a possibly-attacking client.
- The audit log is what an *operator* sees. It has the full chain.

If you're debugging "why was alice denied X?" — read the audit log
on the server, not the response body in the browser.

## Read-path gating

Read-side enforcement landed in two PRs with deliberately different
deny models:

- **Per-entity responses**: deny is shaped exactly like
  not-found — a 404 indistinguishable from a nonexistent id.
- **Aggregates**: lists and pagination
  metadata are shaped exactly like "the hidden entities don't exist" —
  filtered sets, filtered totals, no cardinality residue.

### Per-entity responses

ACL v1 gates every per-entity-response code path:

| Surface | Hidden-target behaviour |
|---|---|
| `GET /api/v1/<type>/<id>` | 404 with the same `not_found` body as a nonexistent id; no `ETag` header, no `If-None-Match` honoured |
| `PATCH/DELETE/POST` on `/api/v1/<type>/<id>` | 404 with the same `not_found` body, BEFORE body parse / `If-Match` / `IsLocked`; a malformed PATCH body on a hidden id returns 404, not 400 |
| `?include=*` and `?include=<type>` neighbours on any GET | hidden neighbours silently omitted from the `included` map; one batched `store.GraphQuery` per neighbour-type (not per neighbour) |

The deny shape is "indistinguishable from not-found." An attacker who
can probe URLs sees only 404 for every hidden entity, regardless of
verb. The 403 path is reserved for **visible-but-write-denied** — a
principal who can read the type but not write to that specific
record. That 403 still carries `rule_kind` / `rule_id` for
operator debugging.

### Retired ids redirect only to a readable successor

A rename or a conversion retires the old id. A `GET` of
`/api/v1/<type>/<id>` or `/api/v1/_views/<type>/<id>` that misses on a
retired id answers `307` to the successor, with `Cache-Control: no-store`.
It does so only when the caller may read the successor in the request's
world: the successor passes the row gate, the face gate and the world,
through `visibility.Resolver.Successor`. Every other caller gets the
unchanged 404 or 422, so a hidden successor answers exactly like an id
that never existed. A failed lookup is answered as that same miss.

Writes never redirect: a write sent to an old id must not land on an
entity the caller did not name.

The redirect discloses nothing new. The mapping from a readable
successor back to the old id is already served by mention resolution,
which gates it the same way.

### Writes need read access to the row

The entity manager applies the same rule, so it also holds for writes
that do not come through HTTP: the remote MCP, Lua scripts and actions,
webhooks, scheduled tasks, background trigger jobs and CalDAV.

- An update, patch, delete, soft delete, rename or version tag of a row
  the caller cannot read fails as not found, before the write is
  authorized. A whole-entity delete or rename passes this check when the
  caller can read at least one face. A delete then needs the grant on
  every face, so a hidden face can still change its answer.
  A rename is authorized once for the whole entity from the caller's
  `rename:` grants, so a hidden face does not change its answer.
- A relation create, update or delete fails as not found when the caller
  cannot see the edge. The head needs a readable face. The tail needs a
  readable face, or the named face when the edge is tailed at one. A
  source the caller cannot see is treated as missing before the write is
  authorized, so the authorization answers as it does for a missing
  source.
- A copy from a source face the caller cannot read fails as not found. A
  copy onto a stored target the caller cannot read is refused as an id
  that is already taken. The refusal does not name the target's type.
- A CalDAV `PUT` to a to-do the caller can no longer read gets the same
  `404` as a `PUT` to a deleted one, and a CalDAV `DELETE` of one gets the
  same `404` as for an unknown href.
- An update that makes the row unreadable to the writer afterwards is
  allowed.

Writes without a read policy are exempt: a project without `acl.yaml`,
`rela.bypass_acl`, trigger cascades, and the writers that go to the
store directly (data migrations, import without `--mapping`, normalize).

### The `rela` CLI gates writes, not reads

The CLI acts as the operating-system user: the principal is `$USER` (or
`$USERNAME`), used directly as the graph identity. There is no
`principal_property` lookup, so `USER=PERS-alice` acts as `PERS-alice`.

- **Reads are not gated.** `rela list`, `rela show`, `rela trace` and the
  other read commands read the store directly. They return every entity
  and every property value, whatever the principal's roles. A principal
  with no role at all sees the same output as an admin.
- **Writes are gated.** `rela create`, `update`, `delete`, `link` and the
  other write commands go through the entity manager under the
  principal's roles, so the rules above apply: a row the principal cannot
  read is reported as not found, and a missing grant is a `forbidden`
  error. Field write grants (`fields:`, `options:`) are not
  checked; see "Field write grants on MCP and scheduled scripts".
- If `$USER` is empty, the principal cannot be resolved. The CLI logs a
  warning and every gated write is denied; reads still return everything.

`rela channel` and `rela lease` are the exception: they go through their
services, which apply `acl.yaml` to reads as well as writes.

**`--run-as`.** `--run-as NAME` or `RELA_RUN_AS=NAME` makes the CLI and
stdio `rela mcp` act as a job identity instead of `$USER`:

- Only `system:` and `integration:` names are accepted, in lowercase ASCII
  letters, digits, `-`, `_` and (for `system:`) `:`. A person's name is
  refused, so the flag cannot impersonate a human. The charset rules out
  invisible format characters and look-alike letters. rela's own identities
  are refused, so a message cannot pass for a trigger post, a scheduled task
  or a mail delivery. `principal.IsRelaIdentity` holds the list.
- A `$USER` in the `system:` or `integration:` namespace, in any letter
  case, is refused, so a job identity can only enter through `--run-as`,
  with these checks. A `$USER` with an invisible character is refused too.
  `$USER` is otherwise free-form, so a name spelled with look-alike letters
  from another script can still display like a job identity; ACL grants
  match the exact name, so it gains no access.
- The identity carries no principal type and no roles. Only `acl.yaml`
  `assignments` (or a user entity) give it access.
- The OS user who asserted it is recorded as `asserted_by` in every graph
  audit record of the command. It is the account of the process's user id,
  not `$USER`, so the environment cannot name someone else. A uid with no
  account is recorded as `uid:N`. The cgo-free Linux binaries read
  `/etc/passwd` for this, so an account that only a directory service
  (LDAP, SSSD) knows is also recorded as `uid:N`. Version history
  records user and tool only. Channel posts, edits, removals and creation
  keep no record of the OS user; their author is the job identity.
- A command that acts as no one refuses the `--run-as` flag and ignores
  `RELA_RUN_AS`.
- `rela scheduler` refuses the flag, and `rela-server` and `rela-desktop`
  refuse to start while `RELA_RUN_AS` is set: their identity comes from a
  verified login or the desktop user.

The name is self-asserted, so it is attribution, not authentication. It
keeps an honest agent inside the roles the project gave it; it does not stop
a local user, who can name any job identity or edit `acl.yaml`.

This is deliberate. Whoever runs the CLI can read and edit the project's
data files, or connect to its database, directly, so read gating there
would not protect anything. Do not rely on `acl.yaml` to keep data from
someone with shell access to the project. Give such users access through
`rela-server` instead.

### Invariants downstream maintainers MUST preserve

- **No `ETag` on deny.** Suppressing it is what closes the
  cross-principal cache poisoning surface. A future change that
  emits an `ETag` on the 404 path turns a denied principal's
  `If-None-Match: <alice-etag>` into a 304 — confirming existence.
- **All conditional-request headers short-circuit on deny.**
  `If-None-Match`, `If-Modified-Since`, `If-Match`,
  `If-Unmodified-Since`, `If-Range` MUST be consulted only AFTER
  the visibility probe passes. Today's handler emits only `ETag`,
  but the next maintainer to add `Last-Modified` needs to land the
  deny-side suppression in the same change.
- **The method dispatcher consults URL shape only.** Routing
  `GET/PATCH/DELETE/OPTIONS` for a path MUST NOT consult entity
  existence — the per-method handler is the gate. Otherwise an
  OPTIONS response shape becomes an existence oracle.
- **`?include=` uses the consumer-side `readGate`, batched per
  neighbour type.** A hub entity with 50 neighbours triggers ≤
  `O(distinct-types)` `GraphCount` calls, not 50. Future include
  surfaces (e.g. nested includes in a list response) MUST go through
  the same gate.

### Lists and pagination

Anything that enumerates entities of a type returns only the visible
subset, with no leak surface revealing hidden cardinality. The list
pipeline (`scopedSortedEntities`, shared by `GET /api/v1/<plural>` and
`/api/v1/_position`) resolves the read scope **first**:

- **AllowAll** — a global role grants read on the type; the pre-ACL
  load path runs unchanged.
- **DenyAll** — no role grants any read; the pipeline returns empty
  **before** the search backend, structured filters, or sort run. A
  denied principal cannot probe backend latency (or induce index
  load) through `?q=`.
- **Query** — read is conferred via role-relations; a composed
  `store.GraphQuery` selects the visible subset, and search / filter /
  sort operate on that filtered slice only.

Every pagination surface derives from the post-filter total:
`data.length`, `meta.total`, `meta.has_more`, `X-Total-Count`,
`X-Page`, `X-Per-Page`, and the `Link` header rels — `rel="next"` is
absent when no *visible* next page exists, even when hidden pages
exist after it. A `Link` header over 2 KB is left out.

### Invariants downstream maintainers MUST preserve (aggregates)

- **The DenyAll short-circuit precedes the search backend.** A
  regression test pins the searcher at zero calls on the deny path.
  New work in the list pipeline must keep the scope resolution first.
- **Search runs after ACL, on the filtered slice.** This ordering is
  the contract the `/_search` gate (below) generalized to
  mixed-type search; a mock-asserted test pins
  GraphQuery-before-search on the list pipeline.
- **No count from an unfiltered source.** Any new aggregate (badge,
  dashboard card, export count) must derive from the gated set, never
  from `Store.CountEntities` on a principal-reachable path.
- **Update/delete grants imply read grants; create does not.** The policy
  loader rejects a role with `update: [x]` (or `delete: [x]`) but no covering
  `read` entry at boot (structured error naming the role and type) — you must
  read a type to modify or remove it. **Create is exempt**: a role
  may `create: [x]` with no read of `x`, reading back only what it authored via
  a role-conferring relation (e.g. `created-by`). This lets a "submitter" create
  a type yet see only its own entities of that type, with the normal Create
  button still shown (the affordance derives from the `create` grant). The
  invariant covers the `update:`/`delete:` lists; the affordance grant maps
  (`fields:` / `options:` / `relations:`) restrict surfaces within an authorized
  write and never confer writability by themselves, so they are intentionally
  outside the check.

### Roll-ups gate before they fold

A roll-up property is an aggregate over the graph, so it follows the same
order. Its value is computed per reader and never cached across readers.

1. Only source rows the reader may read get a value.
2. Every entity a roll-up reaches is gated with the reader's read query, at
   the row the reader's world ranks first, inside the walk. A hidden entity
   is not counted, and an `along:` walk does not go on through it. A hidden
   project therefore also hides the folders above it from this reader.
3. A node condition or a `where:` is judged on the row as the reader sees
   it. A property hidden by `visible:` reads as unset, never as its default.
4. The values are folded.
5. The value is dropped on a source row where `visible:` hides the roll-up
   property.
6. List counts are computed after the list condition.

`siblings_before:` follows the same rules. A sibling or a parent the reader
cannot read is not there for this reader, and a hidden ancestor ends a
climb. The roll-up is absent for every child of a parent when the reader may
not read `_order_in` on the edge of a sibling the reader can see. The edges
of hidden siblings are not judged, because absence would then reveal that a
hidden sibling exists.

A nested roll-up gates twice: the outer roll-up gates the related entities,
and each inner roll-up gates every entity it visits. When an inner value is
absent for the reader, the outer value is absent too.

Walks are bounded, and every bound fails closed. The row cap and the edge
ceiling apply per source row: the roll-up has no value for that row, and a
list condition on it does not match the row. Other rows on the page keep
their value.

- Only rows the reader may read count toward the row cap of 50,000.
- Each step of a walk (an `along:` hop, or the edges of a `siblings_before:`
  walk) reads at most 50,001 edges per source row, before they are gated. A
  row over that ceiling has no value.

A timeout applies to a whole statement or call, not to one row. On
PostgreSQL every roll-up statement runs with a 5 second `statement_timeout`.
On SQLite one roll-up call stops after 5 seconds; a call computes the
roll-up for up to 1,000 rows. When a timeout fires, the roll-up has no
value for any row in that statement or call. A list or a count whose
condition holds a roll-up runs under the same timeout. When the store
answers the condition and the timeout fires, the request fails with an
error and returns no rows. When the condition is evaluated in Go, the rows
without a value do not match: the request succeeds and leaves them out.

Edges are read before they are gated, so the number of hidden rows near a
row the reader can see affects how long the request takes, and whether a
row passes the edge ceiling. This is an accepted residual: the signal is
coarse, and a timeout or a ceiling fails closed.

**An entity page tab scoped by `along:` walks the same way** (TKT-EEPNKCM).
The walk runs in one store statement from the page's entity, and every entity
it reaches is gated with the reader's read query, so it does not go on
through an entity the reader cannot read. The ids it returns only narrow the
list read, which gates and redacts every row again. Over the row cap or the
edge ceiling the request fails with `422 read_too_large` instead of leaving a
value out. The 422 is the coarse signal named above, now explicit: the reader
learns that one step from an entity they can read follows more than 50,000
edges, hidden ends included. The reader picks the page's entity but not the
path, which is configuration. A timeout is an error, as for a roll-up
condition the store answers.

**A `visible:` `when:` cannot read a roll-up.** The policy fails to load with
an error naming the property. The roll-up is computed through the read gate,
so a gate that read it would be circular.

### Global search (`/_search`)

The search view runs through `search.VisibleSearcher` — a seam that
executes a free-text query restricted to a per-type visibility scope.
The httpapi layer resolves the principal's `ReadQuery` verdict for
every schema type into a scope map; the searcher guarantees no hit
outside that scope is ever yielded. The conformance suite
(`storetest.RunVisibleSearchTests`) pins the contract for every
implementation: any new searcher must pass it.

Key properties:

- **Scope lookup is fail-closed.** Exact type entry → reserved `"*"`
  wildcard entry → deny. With no ACL configured the gate supplies
  `{"*": allow-all}`, so entities whose type is absent from the
  schema stay searchable exactly as before ACL existed. Under a
  policy, no wildcard is emitted — an off-schema type (removed
  from `schema.yaml` while its files remain) is hidden from
  search rather than leaked.
- **The result limit applies after visibility.** `/_search` returns
  at most one page: `limit` rows, or 1000 without a `limit`, for free
  text and structured queries alike. `page` reads the next page;
  `meta.total` counts the visible matches and `meta.has_more` says a
  later page holds rows. Free text ranks only its 1000 best hits, so
  its `meta.total` is a lower bound; `meta.capped` is set when a page
  reaches the 1000th hit and more hits matched.
  The bound counts *visible* hits. A
  pre-visibility cap would starve restricted principals — the top
  candidates may all be hidden while their own matches rank below.
  Both gate placement and limit placement are pinned by conformance
  cases on every backend.
- **Two implementations, one contract.** The fs/memory builds wrap
  the regular searcher in a generic filter (`search.NewVisible`,
  batched `MatchingFaces` probes — in-process, cheap). The postgres
  build composes visibility into the search SQL itself
  (`pgstore.SearchVisible`): hidden rows never leave the database,
  the `LIMIT` is post-visibility, and there is no hidden-ROW work to
  measure through timing. The `visible:` grant checks of a
  field-scoped search also run in that SQL; only the judgement of
  which fields matched stays in Go.
- **That last point is about rows, not fields.** Entity-level
  filtering is pushed into the query, so a hidden row costs nothing
  observable. Property-level `visible:` redaction is different: it
  runs in Go over rows that were already fetched, so a response
  carrying redacted fields does marginally more work than one that
  does not. Redaction is **not constant-time**, and that is a
  deliberate trade rather than an oversight.

  Pushing it into the store would mean expressing per-principal
  `visible:` grants — including ones conditional on graph predicates
  like `has_relation` — as a query, reimplemented for every backend.
  That is a permanent, backend-multiplied correctness burden on the
  most security-sensitive code in the tree, bought against a signal
  measured in the microseconds a redaction loop takes over an
  already-loaded row, by an attacker who must already hold a valid
  principal and already know which field to probe.

  Worth stating plainly: this residual signal exists *because* rela
  does field-level redaction at all. Most applications have no
  central point where entity access is decided, and no field-level
  visibility to speak of — a "hidden" field is one the template
  happens not to render. Here the enforcement is structural
  (the search handler has no access to the store except through gated
  reads, precisely so gating cannot be forgotten), and the timing edge is what remains after the hard
  part is solved.
- **No cap before the access check.** No backend caps the number of
  matches before the access check, so rows a reader cannot see never
  take the place of rows they can. The default build keeps a short
  record of every match in memory for one request, about 1 KB each. A
  search that matches most rows of a very large project therefore uses
  more memory and takes longer. A free-text query that also has
  property filters reads the properties of every match it may show.
- **Deny short-circuit.** An all-denied principal gets `data: []`
  without the search backend being invoked at all (no latency
  probe); a recording-searcher test pins zero calls — and exactly
  one call for a granted search.
- **Visible hits don't expose hidden neighbors.** Search results
  serialize without relation maps (`includeRelations=false`, pinned
  by test): a visible hit that relates to a hidden entity exposes no
  hidden ID or title through any field of its body.
- **Errors carry constant detail.** A visibility-evaluation failure
  maps to `500 acl_query_failed` / `504` / silent-on-cancel exactly
  like the list pipeline; a plain backend failure maps to
  `500 search_failed`. Raw backend error strings go to the server
  log only. (Previously these errors were silently swallowed into
  empty results.)

### Caching: per-principal responses

Under ACL, `/api/` responses differ per principal. Two layers keep
caches from leaking one principal's view to another:

- All `/api/` responses already carry
  `Cache-Control: no-cache, no-store, must-revalidate`.
- When `--principal-header` is configured, responses also carry
  `Vary: <that header>` — defense in depth for any cache layer that
  ignores `no-store`.

### Query accounting is a Debug-only diagnostic

With `-verbose`, every API response carries a `Server-Timing` header with the
number of SQL statements the request issued and their summed database time,
and the log gets one `request` record per request (see
`docs/postgres-backend.md`, "Observing query cost"). Below Debug neither
exists. The gate is a security property, not a convenience: on a path that
still resolves neighbors one by one, the statement count varies with rows the
principal cannot see, so a machine-readable count on every response would be
an existence channel of exactly the kind the row-level rule above forbids.
Wall time is already observable by any client and is accepted as coarse
timing exposure; the statement count is not, and stays an operator tool.
Do not enable `-verbose` on a multi-principal deployment to "get metrics" —
put the numbers in the log, not on the wire.

### Sidebar menu structure is principal-independent

The sidebar's *structure* (groups, labels, links) reveals schema
shape, not data shape. It is served identically to every principal
**except** for entries an operator explicitly marks with a
`permission:` (see GUIDE-data-entry, "Hiding entries a user cannot act
on"). The sidebar carries no per-principal data of its own.

That exception is a **UX convenience and is not a confidentiality
control** — the distinction matters, because the reasoning that once
argued against per-principal menus still holds:

- The schema is not a secret; it is served by `/api/v1/_schema`.
- Neither is the navigation config: `/api/v1/_config` serves the whole
  tree, `permission:` values included, to every principal.
- A hidden entry's target enforces exactly what it enforced before. Type
  the URL and you reach it; a list still returns its ACL-scoped rows,
  which for a principal permitted to read none of them is an empty list.

So `permission:` on a nav entry buys tidiness, not protection. Never
reach for it in place of a read grant, and never assume an entry's
absence means a principal cannot get at what it points to.

**Entity lists in the sidebar keep this property**. A
navigation `entities:` item lists entities as links, but the sidebar
payload carries only its definition: the type, the query scope and the
sort. The browser fetches the rows from the ordinary list endpoint,
which applies the read ACL, the world and faces and the scope, exactly as
it does for a list page. So two principals get the same sidebar and
different links, and a principal who may read none of the entities gets
no links. The one channel this adds is the one a list page already has:
whether the item shows any links at all.
**A space `permission:` works the same way.** It keeps a space out of
the switcher of a principal who does not hold the permission. It is a
UX filter, not concealment: `/api/v1/_config` still serves every space,
and the lists and entities of a hidden space stay reachable by URL under
the normal ACL. A space is an entry point, not a security boundary.

**Dashboard cards work the same way**. A `permission:` on a
`dashboard.cards[]` entry omits that card from `/api/v1/_dashboard` for
non-holders, on exactly the reasoning above: the card's query already runs
through the ACL-scoped search path, so a principal who may read none of the
matching entities already sees a card reading `0`. Hiding it removes a useless
tile and nothing more — the query remains runnable, returning precisely the
rows it always did.

The card list needs its own endpoint because `/api/v1/_config` is
principal-independent by design and must stay that way: it keeps serving the
whole `dashboard:` block, `permission:` values included, to everyone.
`/api/v1/_dashboard` is the per-principal view; `_config` is the config. Do not
collapse them.

**List buttons work the same way.** A list's `toolbar_actions:` button is
offered through the list response's `_actions` (`action:<id>`) only to
principals who hold the action's `permission:`. That is placement, not
protection: `POST /api/v1/_action/<id>` checks the permission again on every
run, exactly as for a sidebar action, and the script's writes stay bounded by
the caller's own ACL. The key reveals only a verdict about config, which is
not secret; it carries no entity data.

**A role from a role relation counts for the menu gates**. The
`permission:` of a navigation entry, page tab, space or dashboard card counts a
role the principal holds globally, or through a `role_relations:` edge on any
entity (with its `when:`, and narrowed by the client ceiling). This widens
nothing: the gates decide what to render, and the read path still gates every
row and field. The edges are read once per request, one query per role relation
that confers a role. If that read fails, no such role counts: the element is
shown only when a global role grants the permission.

Every gate that allows an action counts global roles only: commands, actions
(list buttons included), documents (`allow_acl_bypass` included), the built-in
permissions (`history:read`, `config:edit`, `comment:read` and the others),
flow jobs, and `requires_permission`. There the permission is the whole check,
and a role held on one entity must not grant it everywhere.

**Nav status counts are per principal and live apart from the sidebar.**
A `status:` rule on a nav entry puts a count next to it. A count is about
data, so it is served by `/api/v1/_nav_status` and never by `_sidebar`,
which keeps the sidebar identical for every principal; the sidebar only
carries each entry's `status_key`. The count is taken over the rows the
list shows that principal. Rows are gated before they are counted. A rule's
condition is judged on the redacted row, or in the store when every field
it reads is visible to the principal on every row, so a count never depends
on a hidden value. The response is `no-store`, never cached across
principals.
An entry hidden by `permission:` gets no count.

**Step done marks follow the same rule.** A `done_when:` on a page tab
puts a check on the step number. Whether a step is done is about data, so
it is served by `/api/v1/_page_status`; the sidebar only carries the
tab's `done_check` flag. The verdict is taken over the rows the step's
list shows that principal, after gating and redaction, so a property the
principal cannot see counts as empty. A list with no visible rows is never
done. The response is `no-store`.

**Generated nav entries are per principal too.** A group with `items_from:`
lists entity titles, and a title is data. So the entries are served by
`/api/v1/_nav_items`, never by `_sidebar`; the sidebar carries only the
group's `items_key`. The entries are the rows the list shows that principal:
rows are gated, each row is redacted before its title is taken, and
`truncated` is computed after that filtering. A letter badge taken from a
related entity appears only when the principal may read that entity and its
title. The response is `no-store`. Child entries and counts
(`items_from.children`, `items_from.status`) follow the same rule: a relation
query only narrows the candidates, and the rows themselves pass the child or
counted list's row gate before they are shown or counted. A hidden row is
never counted, and a child count covers only the shown children.

**Backlinks are gated per source.** The "Mentioned by" panel and a view's
`mentioned_by` step list only the sources the principal may read, each at
the face the world serves. Their `truncated` and `incomplete` flags have one
accepted exception: the index scan reads at most 10,000 entries, unreadable
ones included, so a flag can be set when more than 10,000 sources you cannot
read mention the entity. Short of that, the flags say only that more readable
sources exist.

The same holds for the rest of the app's configuration.
`/api/v1/_config` serves lists, views, kanbans, documents and
navigation in full — including a document's `permission:` value. Your
`app.yaml` is an operator-authored file that lives in your
repo, so its keys, script paths and permission names are already
disclosed; withholding them from the API would conceal nothing. A
capability a principal lacks is refused at the endpoint with a **403
that names it**, not hidden behind a 404 pretending it does not
exist — an operator reading that error can act on it.

Entity ids are the opposite case, and the distinction is the whole
point: there the uniform 404 is required, because whether an entity
exists is a genuine secret.

Note this section rejects per-principal menu hiding as a *security*
measure. Hiding entries a user cannot act on is still wanted as a
**UX** improvement and is tracked separately; if that lands, the
filter is an affordance — the endpoints keep enforcing independently,
and a hidden entry stays reachable by direct URL.

## ACL fail-loud and middleware scope

The `attachACLRequest` middleware:

- **Wraps `/api/` paths only.** The SPA shell at `/` and static
  assets at `/static/` `/assets/` bypass it. A misconfigured
  principal stamper that throws `ErrUnstampedPrincipal` returns
  500 on `/api/v1/...` but lets the UI keep rendering. Otherwise
  operators would be locked out of the very surface they need to
  diagnose the misconfig from.
- **Fails closed inside `/api/`.** When ACL is configured and no
  `acl.Request` can be attached, the request is refused rather than
  proceeding without one. Silent fall-through was a fail-open path:
  every read became AllowAll because the read handlers couldn't tell
  "no ACL" from "ACL but no principal." A request no resolver named a
  user for (no proxy header, no `RELA_DEV_USER`) gets 401
  `unauthenticated`, the answer the JWT gate gives a missing
  assertion. A principal the stamper never set, or one with an
  unknown tool, is a wiring fault and gets 500
  `acl_unstamped_principal`. When every request gets the 401, the
  server usually has no identity source; the 401 detail and a startup
  warning point to `$RELA_DEV_USER`, `--principal-header` and
  `--jwt-*` (see [Server security](server-security.md)).
- **Refuses script reads when the read gate cannot be built.** If an
  `acl.yaml` is configured but the visibility decorator fails to
  construct, script runtimes (data-entry actions, `export_render`,
  and the IdP webhook) receive a refusing reader rather than the raw
  store: every read returns `read gate unavailable; refusing to read
  ungated`, logged at ERROR at the wiring site. Degrading to ungated
  reads would be an unbounded silent disclosure on the unattended
  paths, where nobody is watching a warning. Note the asymmetry with
  traversals: `trace_from`, `trace_to` and `find_path` cannot report
  an error, so a refused traversal looks like an empty result to the
  script — correlate with the ERROR log by timestamp when a script
  reports an unexpectedly empty graph.

A project with **no** `acl.yaml` is unaffected: that is a deliberate
"no access control" configuration, not a fault, and scripts there read
the full graph exactly as they always have.

**When a trigger script legitimately needs more than its caller can see**,
the sanctioned route is `rela.bypass_acl`, not widening the policy. In a
trigger script, its `admin` handle carries `get_entity`, `list_entities` and
`get_relations` beside the write methods, and all of them read raw. That
keeps the privilege scoped to a closure and visible at the call site, and
it leaves an `acl-bypass-read` audit row. Relaxing a role in `acl.yaml`
would widen access for every read on every path, with nothing in the log
to show for it.

The operator opts in with `allow_acl_bypass:` on the script's config
entry, and the value depends on where the script runs:

- A trigger's `script:` output in `flows.yaml` takes `read`, `write` or
  `read+write`.
- A `documents:` entry takes `read`.
- A data-entry action takes only `write`. That gives `admin.update_entity`
  and no other method, limited to the action's `elevated_updates:`. See
  [Elevated data-entry actions](#elevated-data-entry-actions).

The Lua scripting guide describes each handle.

### An elevated document is trusted code

A `documents:` entry may also declare `allow_acl_bypass: read`, so its
render can compute over rows the reader cannot see — a benchmark against
peers whose records are invisible to them. No `acl.yaml` role expresses
that: granting enough to *compute* the benchmark grants enough to
*enumerate* the subjects.

Understand what that gate means, because it is not what it looks like:

> `permission:` on an elevated document grants **"may read whatever this
> script reads"** — not "may view this report".

Once the render elevates, the ACL no longer bounds its **output**; only
the script's own discipline does. A script that prints the rows it read,
rather than a statistic derived from them, has published them to every
holder of that permission. Nothing in the system prevents this, and
nothing can: the aggregation *is* the confidentiality boundary.

So the mitigation is procedural, and it must actually happen:

- **Review the `bypass_acl` block before deploying.** That review is the
  control. The `allow_acl_bypass:` key exists in config precisely so a
  reviewer sees which scripts need it.
- **Treat the permission as equivalent to the read grant** the script
  performs, when deciding who holds it.
- **Elevated reads are audited** (`acl-bypass-read`), so use is
  answerable after the fact — but the row records *that* raw reads
  happened, not what reached the page.

An elevated document additionally requires a configured `acl.yaml`: under
no policy the permission names a capability nothing can withhold, so the
render is refused rather than served to everyone. Writes are refused
outright — a render is a `GET`.

### Elevated data-entry actions

A data-entry action may declare `allow_acl_bypass: write` with an
`elevated_updates:` block. Its script can then set the listed properties
on rows the caller may read but may not update. A typical use is a
`status` that only a `submit` action may change.

The `permission:` of such an action grants **"may update the listed
properties on any row I can read, as far as this script allows"**. It
does not grant "may submit my own record". The ACL no longer decides
which row is written:

- **The caller picks the row.** The action receives the entity id from
  the request. Any row of a listed type that the caller can read is a
  possible target, including rows the caller did not create.
- **The script must check ownership and state.** Before the elevated
  update, the script must confirm that the caller may act on this row,
  for example that the row's owner is `rela.principal.user`, and that the
  row is in the state the action expects, for example `draft`. An
  `available_on.when:` condition is a useful first check, but the script
  is the control.
- **Field write rules do not apply.** `acl.yaml` `fields:` rules for
  `update` do not restrict a data-entry action script, elevated or not.
  Elevation adds one thing: the write skips the row-level `update:`
  grant.
- **Same-entity triggers are part of the write.** A trigger's `set`
  output on the same entity is stored with the elevated update and is not
  checked against `elevated_updates:`. A trigger's `script` output the
  write starts runs with the caller's normal access, or as `run_as` for a
  background script, unless the trigger's script sets its own
  `allow_acl_bypass`. The action's elevation does not carry over to it. A trigger's `create` output can create an
  entity without the caller's role grants. The link to the new entity and
  standalone `relate` outputs check the caller's relation create grant.
  Only a standalone `relate` can set its own `allow_acl_bypass: write`.
  Managed relations remain protected.

Elevation lifts only the role grants. Every other write check still
applies, through the same code as a normal write, and a refusal is a 403
with a `denied-write` audit row:

- The caller must be able to read the target row. A row the caller cannot
  read is reported as `entity not found`.
- **Client ceilings still apply.** A client restricted by
  `client_baselines` or `scope_grants` that may not update the type, for
  example a read-only app token under `deny_write: ["*"]`, is refused.
  Elevation never lifts the limits of the client the caller acts through.
- **`unmatched_principal: reject` still applies.** A verified identity
  with no user entity is refused, even when its asserted roles grant the
  action's `permission:`.
- A request without a usable identity is refused.
- A read-only instance refuses the update.
- When the action runs on one entity (`available_on:`), an elevated
  update of that entity fails if the entity changed after the action
  read it.

Review the script like the `acl.yaml` rules it bypasses, and give the
permission only to principals who may hold that update grant.

## Property-level redaction (`visible:`)

Entity-level filtering decides whether you see an entity at all. The
`visible:` grant is the orthogonal, finer cut: a field denied by
`visible:` is **omitted from the response `properties` map** even on an
entity you are allowed to read. This redaction is applied by the
data-entry serializer on **every** HTTP read shape — per-entity GET,
list rows, `?include=` peers, and `/_search` results — not just the
write form. When the hidden field is the entity's display property, the
`_title` falls back to the entity ID so the redacted value cannot leak
through the title. See [GUIDE-acl-overview] for how `visible:` grants
are written.

**Roles combine by union.** A field is visible when any role the principal
holds on the row allows it. A role with a `visible:` block for the type
allows what the block grants. A role without one allows every field when it
reads the row's type and face, and nothing when it does not.
The same rule holds for `fields:` and `options:` with `update` (or `create`
on a create) as the verb. So a role conferred by an edge, such as a
`watches` edge conferring `watcher`, never hides a field from a principal
whose other roles show it. A principal whose only grant on the type is the
conferred role still gets exactly that role's block. The client ceiling is
applied after the union and only removes. See [GUIDE-acl-overview] for the
full rule.

**Upgrading.** Before this rule, holding a role with a block narrowed every
other role the principal held on that type. A policy that relied on that,
for example a `watcher` block meant to hide fields from an `editor` who also
watches the ticket, now shows those fields. Give the wider role its own
block if it should see less. An `everyone` role that holds a block's verb on
a face of the type, without a block of its own, now opens that block on that
face: `read` opens `visible:`, `update` and `create` open `fields:` and
`options:`. `rela acl audit` reports it as `A14-everyone-opens-field-block`
(high), naming the faces, and rela logs the same as a warning when it
loads `acl.yaml`.

**Search cannot be a hidden-field oracle.** Redacting the response body
is not enough on its own: the full-text index still contains a hidden
property's text, so a query that matched *only* that property would
otherwise return the entity as a hit and confirm the value by its mere
presence (search a candidate postcode against a hidden address field →
guess oracle). `/_search` closes this inside the search itself. For each
entity type, the request's `visible:` grants are compiled once into a
field allowlist: which properties are gated, and which of them each grant
shows on which rows. A grant's `when:`, and the role relation that confers a
local role, become store predicates. The allowlist follows the role union:
a role without a `visible:` block for the type shows every property on the
rows it applies to and reads. The search backend applies the
allowlist to every candidate row, so the result limit counts only hits that
survive. Each backend checks a page of hits in one batch. On PostgreSQL the
search query itself reports which grants hold on each row. Nothing calls back
into the ACL per hit.

A hit is **dropped** when every field it matched is one the principal may
not see. A hit that also matched a *visible* field, or the id or content
(which are never property-gated), still surfaces, with the hidden property
redacted from its body. A property the schema does not declare is never
gated. The suite `storetest.RunFieldScopeSearchTests` pins this on every
backend, including a comparison with the Go matcher on generated data.

Every backend decides which fields matched in Go, with the same case folding
the search index was written with. PostgreSQL's `lower()` folds some
characters differently: it turns 'İ' into "i" plus a combining dot, where Go
turns it into "i". A match judged with `lower()` could count a visible field
that the search did not actually match on, and so return a hit whose only
real match was hidden. Bleve reports the fields its own fuzzy and wildcard
rules matched, and never a field they did not.

**A `visible:` condition must be answerable by a store query.** Because
search applies `visible:` inside the store query, every `when:` in a role's
`visible:` block must lower exactly to store predicates. The policy fails to
load otherwise, and the error names the role, the type, the index and the
field. A condition may be an AND of:

- property equalities: `entity.status == 'open'`,
  `entity.assignee == current_user.id`, `is_current_user(entity.assignee)`;
- `related(...)` terms. A constraint whose value is the target property's
  schema default also matches a target on which the property is unset or empty,
  as described under [`related(...)` in a grant's `when:`](#related-in-a-grants-when).

Refused in `visible:`: `or`, `not`, ordered comparisons, `~=`,
`has_role`, `has_global_role`, `has_relation`, `count_relations` and
`has_current_user`. To show a field to whoever holds a role on the entity,
confer that role with `role_relations` and give the role its own
`visible:` block; local roles are honored exactly. The rule applies to
entity `visible:` only. `fields:`, `options:` and relation-meta `visible:`
keep the full predicate vocabulary.

**Relation meta is redacted the same way.** A relation carries its own
property map (`meta`), and a role's `relations:` grant can add a `visible:`
block beside its write-side `fields:` block to redact those per-field:

```yaml
roles:
  owner:
    relations:
      ticket:
        - relation: employed-by
          visible:
            - field: salary          # only `salary` visible; every other
                                      # meta key on the edge is closed-world hidden
            - field: approval_note
              when: "has_role('hr')"  # conditional, same predicate vocabulary
```

The block is keyed on the relation's **source** entity type (the `from`
side owns the grant), and redaction runs on every browser-reachable relation
read shape — the `/relations` map, the single-relation-type GET, and both the
outgoing and incoming direction (an incoming edge resolves its grant against
the true source, not the entity being viewed). It also runs on relation
history (see below). The deny universe is the edge's actual
meta keys, so a free-form key never declared in the schema is redacted
too — a caller cannot smuggle a secret past the closed-world by using an
undeclared property name. Relations have no display-title channel, so there
is no `_title` fallback to worry about; the redaction is a straight
value-omission from `meta`. A relation type with no `visible:` block emits
its meta unchanged (permissive default). Roles combine by union here too:
a role with no meta `visible:` list for the relation shows every meta key
when it reads the source row's type and face.

**The last-updated time goes only with a whole row.** A per-entity GET, a
view entry and a relation GET carry `_updated`, the time the row last
changed. It is served only when nothing on the row is hidden
from the caller: nothing in `_redacted` and no field withheld. A
change to a hidden field moves the time too, so on a partly hidden row it
would tell the caller when a field they cannot see changed. On a relation
the test is wider: a caller whose `visible:` list for the relation type
could hide any meta key gets no `_updated`, even when the edge carries none
of those keys now, because the time would say when one was cleared. List rows and
search results never carry it. The relation PATCH takes `If-Match` with the
relation's ETag and answers 412 on a mismatch; its response, like the GET,
is redacted for the caller.

## Field write grants on MCP and scheduled scripts

A role's `fields:` and `options:` grants limit which properties it may
write. The data-entry API checks them on every create and update. MCP on
`rela-server` and scheduled Lua tasks check them too: their
writes go through a field-gated handle of the entity manager. A refused write
names the rule that fired, `field-affordance:hidden`,
`field-affordance:read-only` or `field-affordance:enum-filtered`, and is
recorded in the audit log as a denied write.

The check covers the properties the caller sends, and the body when the
caller changes it. A `fields:` block names the body `_content`; a role whose
block applies to the row and does not list `_content` cannot change the body
of an existing row. The data-entry API, history restore, accepting a comment
suggestion, a merge-conflict resolution and a CalDAV update check the body
the same way. Like the data-entry API, the check refuses a property the
schema does not declare, unless a grant names it.
It does not cover:

- template defaults and trigger outputs, including trigger `script:`
  outputs;
- `_actions` scripts and other server-side writes, which act for the
  operator's configuration rather than for a caller's input;
- the `rela` CLI and `rela mcp` over stdio, whose user can edit the data
  files directly;
- a script running with `allow_acl_bypass`;
- webhook `ingest` writes to properties and body text;
- MCP attachment writes, which need only the update grant on the row. The
  data-entry API also checks the file property’s `fields:` grant;
- copies (`fields: all`) and conversions, which replace the target's body
  without a `_content` check. Guard any copy into a face whose body a
  `fields:` block keeps read-only.

Row grants apply on all of these.

**Upgrading (body text).** A `fields:` block now covers the body. A role
with a block that does not list `_content` can no longer change the body of
a row it may update; add `- field: _content` to keep that. A CalDAV update
now also checks `fields:` grants for the properties it writes, as MCP does.
A refused CalDAV update is answered like any other refused CalDAV write: the
client gets the to-do back unchanged. A value counts as changed when it
differs from the to-do the caller is served, so a correct guess of a property
that `visible:` hides is refused like a wrong one.

**Upgrading.** A scheduled task now fails to write a property its principal
may not write. Grant the task's principal (`system:scheduler`, or its
`run_as` user) the field, or move the write into a trigger. A field is
writable when any role the principal holds allows it: a role with a
`fields:` block for the type allows the fields it names, and a role without
one allows every field if it may update the type. So either name the field
in a `fields:` block of one of the principal's roles, or give the principal
a role that may update the type and has no `fields:` block for it.

## Relation rules on every write path

A role's `relations:` rules decide who may add (`create`) and remove
(`remove`) an edge from a row. They hold on every path that writes for a
caller:

- the data-entry API;
- MCP on `rela-server`;
- scheduled Lua tasks and trigger scripts with `background: true`;
- flow outputs, channel outputs and promotes;
- pulls from a remote, scheduled or with `rela remote pull`;
- CalDAV, where putting a to-do in a collection, moving it or taking it out
  adds or removes the collection's relation;
- `llm:` actions with `apply: auto`;
- references in a `rows` property that add or remove edges (`refs:`).

A refused write names the rule that fired,
`relation-affordance:not-creatable:<type>` or
`relation-affordance:not-removable:<type>`, and leaves a `denied-write` audit
record. An edge that already exists, or is already gone, gets its usual
answer before the rule is asked.

An edge of a whole faced entity must be allowed on each of its faces. A face
the caller cannot read counts as refused unless the rule allows it without
looking at the row, so the answer does not show whether that face exists.

The rules are not asked for:

- edges that other trigger outputs, cascades, templates and a flow's copies add or
  remove, and `_actions` scripts, which act for the operator's configuration;
- the edges of an entity, or of one face of it, that is deleted;
- edges that a relation's `within:` scope clears after another change;
- edges that a declared conversion moves, replaces or drops;
- a script running with `allow_acl_bypass`;
- the `rela` CLI (other than `rela remote pull`) and `rela mcp` over stdio.

The create, update and delete grants apply to these as before.

When an entity is created together with an edge, the new row is judged with
its template defaults and computed values, before anything is written. This
holds for flow and channel outputs, promotes, CalDAV, `llm:` actions, the
data-entry API (relations in a create body and in a batch), and references in
a `rows` property of a new entity. The values the caller sends replace the
template defaults. A value that a hook or trigger sets during the create is not
judged before the write. Write a rule on the values the caller or the template
sets, not on a value a trigger derives from them. A reference that only the
template puts in a `rows` property is not judged, as listed above.

On CalDAV and in an `llm:` action the edge is judged again on the stored
entity. If it is refused then, rela deletes the new entity again as the
caller. Without a delete grant on the type the entity stays, without the edge,
and the error says so.

On CalDAV, adding a to-do to a collection gets a `403` whenever the write is
refused, by a relation rule, the ACL or a limit on memberships. Removing it
from one gets a `403` when a relation rule refuses it. Putting an existing to-do in a collection keeps
a changed title or status from the same request, because that is written first. Some
clients, such as Thunderbird, move a to-do by adding it to the new collection
and then removing it from the old one. The `403` on the first step tells the
client that the move failed. To keep a role from taking to-dos out of a
collection as well, set `remove: false` next to `create: false`.

A channel output is checked before it runs for the create grant only. Its
relation rule is asked when the output writes, because a `when:` can depend on
values that are not known earlier. For the same reason the check of a
`run_as` when `realtime.yaml` loads does not look at relation rules.

**Upgrading.** Earlier versions asked these rules in the data-entry API only.
Work that writes an edge its principal's rules refuse now fails:

- A scheduled task, background trigger script or flow step stops with the rule in its
  error. A flow step that is retried continues at the refused output.
- A remote pull reports the row as failed and tries it again on each pull,
  with one `denied-write` record per try, until the rules allow it.
- A channel output or promote is refused.
- A relation field whose `when:` would depend on a face the caller cannot read
  can no longer be written over MCP or by a script. Earlier the answer depended
  on what that face stores.

Before you upgrade, look in `acl.yaml` for `relations:` grants with
`create: false`, `remove: false` or a `when:`, and check which of the
principals above hold those roles. To allow the write, give the principal a
role that allows the edge, or move the write into another trigger output, such as `relate`. As with
fields, a relation is writable when any role the principal holds allows it.

## Row access by property value

A `when:` on a `read:`, `update:` or `delete:` entry makes access depend on
the row's own stored values. The grammar and the rules for a policy author
are in the [overview](acl-overview.md#access-that-depends-on-a-property).
This section lists what the gates guarantee.

- **One query decides every read.** The condition becomes part of the row
  gate's store query. Lists, totals, search, `?include=`, gantt charts,
  roll-ups and single reads all use that query, so a hidden row is left out
  before anything is counted or added up.
- **Each face is judged on its own values.** A private draft does not hide a
  published face that meets the condition.
- **The load is strict.** A condition the store cannot answer exactly fails
  the load, and so does an unknown key in a role. A mistyped key was ignored
  before; now it is an error. An older rela binary refuses a policy with a
  conditional entry rather than reading it as a plain one.
- **Writes are judged twice.** The check before the write decides the answer.
  Inside the write's transaction rela asks again about the row as it is then.
  This covers updates, deletes, soft deletes and renames. A copy onto an
  existing entity fails when that entity changed since the check. A relation
  write is not judged again: a source row that changes in the same instant is
  judged on its earlier values.
- **Past versions.** A read at an earlier moment judges the condition on the
  row as it is now. An entity deleted since then is hidden from a role that
  reads its type under a condition. Field blocks of such a role grant nothing
  on a past version.
- **Failure closes.** When the store cannot answer a condition, no
  conditional grant counts.
- **A client ceiling only removes.** A baseline that denies a type does not
  turn a conditional role into an unconditional one.

The condition property now carries access control. Its value is written
through the ordinary field gate, so the `fields:` limits of
[MCP and scripts](#field-write-grants-on-mcp-and-scheduled-scripts) apply:
the `rela` CLI, stdio MCP and triggers do not check `fields:`. A trigger in
the Configure space may not write a property that a condition reads.

Changing the property can widen access. A user who may write `privacy` on a
row can open it to everyone who holds the matching role. An update that hides
the row from its own writer is allowed.

## `related(...)` in a grant's `when:`

A grant's `when:` may use `related(...)` to depend on the entities at the
other end of a relation:

```yaml
roles:
  reviewer:
    fields:
      ticket:
        - field: status
          when: "related(entity, 'implements', { status = 'open' })"
```

The traversal reads the graph with system trust, not with the principal's
read gate. Its verdict is therefore the same for every principal, but it
reveals one bit to a principal who cannot read the related entities: whether
the grant applies. Keep such conditions to facts you are willing to disclose
that way. A traversal that compares a property some role cannot see through
`visible:` earns a startup warning naming the grant.

A constraint whose value is the target property's schema default also matches
a target on which the property is unset or empty: missing, null, an empty
string or an empty list. The schema says such a target holds the default, so
the grant follows the value the schema defines. A boolean compares with
`true` or `false`, written without quotes. When the target type or the
property is not declared, there is no default and the constraint matches only
a value that is written. On PostgreSQL, a boolean constraint gets no derived
index, so it reads every target of its type. Prefer a string or enum property
on a large type.

**Upgrading.** Before this change, a constraint on a default matched only
targets that had the value written. Existing grants, `visible:` rules, query
scopes and list conditions that compare with a default now also match
targets on which the property is unset or empty. A grant can therefore apply
to more entities than before. A negated term narrows instead:
`not related(..., { p = default })` now matches fewer rows, so a grant or a
`visible:` rule built on it applies to fewer entities than before. Review any
`when:` that compares with a default and, if the old behaviour was intended,
write the value on the targets or remove the `default:` from the schema.

A state-machine transition's `when:` works the same way. Whether a transition
is performable is served to principals in `_transitions`, so it carries the
same bit and earns the same warning.

A list page or search answers each traversal once for all its rows, not once
per row.

A grant's `when:` answers a row on a named face with its id's answer, as a
trigger's and a transition's `when:` do. A traversal follows
identity-scoped relations only, and those edges belong to the whole entity,
so every face of it gets the same verdict. The properties the condition
compares on the related entities are read at every face of those entities,
including faces the principal cannot read. This is the same one-bit
disclosure described above.

The grant does not apply, rather than guessing, when the traversal cannot be
answered:

- the store query fails;
- the entity is a historical version, such as one shown in the history view.

**Upgrading.** Before this change, a grant whose `when:` used `related(...)`
never applied to a row on a named face. It now applies as written. Review
such grants on faced types, in particular `not related(...)`, which now
passes on faces where the relation is absent. A relation whose scope changed
from `content` to `identity` keeps the edges that were filed on a face, and
`related(...)` does not see those edges. Re-create them as identity edges
before relying on a `not related(...)` grant over that relation.

A relation or property the path names that does not exist is a startup error.
See [Where `related(...)` works](schema.md#where-related-works) for the
other surfaces and how each counts hidden entities.

## Leases

A lease is an advisory claim on an entity: "this user or agent is working on
it until this time". Leases are served over the data-entry API
(`POST /api/v1/{plural}/{id}/_lease`, `/api/v1/_leases`) and over MCP
(`claim_entity`). They never block a write. The ACL decides who may see and
take them.

- **A claim needs read access, then update access.** The read check comes
  first. An entity the caller cannot read gets the same 404 as one that does
  not exist, with the same body as the entity GET, so a claim is not an
  existence oracle. A caller who can read but not update gets 403, and the 403
  names no holder. A renew checks both again; a caller who lost access loses
  the lease.
- **Hidden means nonexistent.** `_lease` is added after the read gate, on the
  entity GET, on list rows and on a view's entry only. A row the caller cannot read never shows
  a lease, and a lease on a hidden entity sends no live-view frame.
- **The status is outside `visible:`.** The holder's free-text `status` is not
  a property, so field redaction does not apply to it. Every principal who can
  read the entity sees the status together with the holder's user name. Holders
  should not write anything there that a reader of the entity may not see.
- **The cap of 32 live leases is per principal, not per session.** A
  principal is a user and a tool, such as the data-entry app or MCP. So all of
  one user's browser tabs share one cap, and all agents running as that user
  over MCP share another. An agent that needs its own budget should run as its
  own user. A label tells agents apart, but does not split the cap.
- **Server clocks must agree.** With more than one `rela-server` process,
  each process decides expiry with its own clock. Keep the clocks well within
  30 seconds of each other, the shortest lease, or a lease can expire early
  on one server.
- **The lease id is a secret.** Only the claim answer carries it. It never
  appears in a GET, a list, a live-view frame or a log line, and the request
  log never records request bodies.
- **Scripts and agents may call the lease routes without a browser origin.**
  `/api/v1/_leases` (renew, release, list) is exempt from the same-origin
  check for a request with no cookie, no `Origin`, no `Referer` and no
  `Sec-Fetch-Site` header, as the data routes and the claim route are. A cross-site page
  gains nothing from it: renew and release act only on the lease named by
  the secret lease id in the body, and the list returns only the caller's
  own leases, which a cross-site page cannot read. A request with a cookie
  and a foreign origin is still refused.

## Batch create

`POST /api/v1/_batch` creates several entities and their relations in one
store transaction. It is served only on a store
that rolls back (SQLite, PostgreSQL); other stores answer 501.

- **Every operation is checked as the caller, before the transaction.** Each
  entity passes the create ACL and the create field gate, and each relation
  the relation gate, exactly as a single create does. One refusal fails the
  whole batch and writes nothing.
- **A hidden end is a missing end.** An existing relation end the caller
  cannot read answers 422 `target_not_found`, with the same body as an id
  that does not exist.
- **A row the caller may create but not read is redacted.** The response
  gives its id and ref only, not its content.
- **Audit and notifications follow the commit.** A rolled-back batch leaves
  no audit records, no events and no rows. A denied operation is recorded as
  `denied-write`, as on a single create.
- **Scripts and agents may call it without a browser origin,** like the data
  routes. A request with a cookie keeps the same-origin check.

## Records

`/api/v1/_records` serves time-series and ledger rows owned by entities. Record types have no grants of their own.

- **Rows follow their owner's row gate.** A caller reads an owner's rows
  only when it can read every stored face of the owner. Otherwise the owner
  is missing, and the request answers 404 like an id that does not exist.
- **Appending needs update on every face.** A face the caller cannot read
  refuses the append. A reversal needs update on every owner in the
  transaction.
- **The owner gate reads the stored faces.** Both checks compare the number
  of stored faces with the number the caller can read. So a caller who reads
  only some faces of an owner learns that a hidden face exists: list
  answers 404, an aggregate that names the owner in its `Owners` filter
  answers 404, and append answers 403, where a fully readable owner answers
  200 or 201. An aggregate without an owner filter answers 200 and leaves
  the owner's rows out. This is listed under "What still leaks".
- **Changing a row of a mutable type needs update on every face** of its
  owner, the same as appending. A row whose owner the caller
  cannot read answers 404 like a row that does not exist. The stored
  revision is compared only after both checks, so a 409 never confirms a
  hidden row. A change refused on a readable owner writes a `denied-write`
  audit line; a request on a hidden owner writes nothing.
- **A captured figure is read by the owner's readers, not computed for
  them.** A scheduler `capture:` task computes a dashboard
  card as its `run_as` and appends the figure to the owner. Every reader of
  the owner then reads a figure folded over rows that `run_as` can read, and
  that they may not. This is the operator's choice in `schedules.yaml`, the
  same flow a script's `rela.append_records` allows. `run_as` is required
  and may not be `system:scheduler`, a sum/avg/min/max is refused when the
  property is hidden on any row, and Configure cannot change a captured
  card. Nothing checks that the owner's readers read no more than `run_as`:
  give the owner a read rule no wider than that. Listed under "What still
  leaks".
- **Aggregates gate before they fold.** An aggregate or a ledger
  transaction counts only rows whose owners the caller can read. A
  transaction with a hidden leg answers 404.
- **Closing a period is ordered against postings** on SQLite and
  PostgreSQL. The owner check, the lock-date read and the insert run under
  the store's write lock.
- **Rows leave with their owner.** A database trigger drops the rows when
  the owner's last face is deleted, and moves them on rename, in the entity
  write's own transaction. An id used again later starts with no rows.
- **Scripts and agents may call it without a browser origin,** like the
  batch route. A request with a cookie keeps the same-origin check.

## Changesets

A changeset is a set of proposed changes that waits for review. Every
assembly has a proposal store: the tenant schema on PostgreSQL, the cache
directory on the other backends. Without such a place the server logs an
error once and stores no proposals: a server without a cache directory, or a
PostgreSQL build whose entity store is not a PostgreSQL store.

- **Proposers read only their own.** `/api/v1/_changesets/mine` lists the
  changesets of the caller, matched on the user, organization, principal
  type and scopes. There is no client id in that key: two clients that
  share all four read each other's changesets. Every other changeset
  answers the same `404` as one that does not exist.
- **The proposer view has no values.** It shows kinds, types, property
  names and review states. A target the caller cannot read now shows as not
  available, with no state, and the count is one total. So polling the
  changeset does not tell what happened to a row the caller lost access to.
- **No hash leaves the server.** The stored version hashes cover hidden
  values too, so no route and no export serves them, nor the review claims or
  the proposer's user key.
- **Tenants do not share proposals.** On PostgreSQL each tenant schema has its
  own changesets and reserved ids.

### Review changeset metadata

`GET /api/v1/_changesets/{id}` returns the changeset ID, visible operations
in `ops` and one `hidden_ops` count. Reviewers see operation numbers,
kinds, targets, body-change flags and states. The `properties` array is
always empty. Schema names are public, but which fields changed on a
specific record is information about that record. Reviewers receive no
values, notes, version hashes or claim tokens. The proposer routes under
`/mine` and `/llm` retain their ownership checks and changed field names.

With a policy, reviewers need the global `proposals:review` permission.
The reviewer must be able to read each stored target, including both ends
of a relation. A bare ID resolves through the request world. An explicit
`ID@face` selects that face in any world the reviewer can access, provided
the reviewer can read the face. For a proposed create and its dependent
operations, the world must admit the candidate face and the reviewer
must have create permission and unconditional read access for that type
and face.
This conservatively hides proposed rows where access depends on their
values. Open, withdrawn and entirely hidden changesets return the same
404 as a missing ID.

### Close a submitted changeset

`POST /api/v1/_changesets/{id}/_close` rejects all remaining pending
operations in one decision. With a policy, grant the global permission
`proposals:review` only to people who may close an entire changeset,
including operations on hidden or erased targets. The caller must have a
known identity. Read-only deployments and clients in proposal mode cannot
close changesets.

The response contains only the rejected count, for example
`{"rejected":2}`. No graph rows change. The audit entry records the reviewer,
proposer, changeset ID, operation numbers and kinds. The changeset keeps
its expiry. An active claim blocks closure with HTTP 409. Even after a
claim lapses, an operation that still has its content requires takeover
before rejection.

### Personal data in changesets

A changeset copies entity values as the proposer saw them, and names the
proposer. It stays in the same database and tenant schema as the entities.

- **Retention is bounded.** A changeset that waits for review expires after
  at most 7 days, and every changeset after at most 366 days.
- **Erasure follows the entities.** Purging an entity, or deleting it on a
  project without soft delete, erases its values from changesets. A soft
  delete leaves them until the purge. `rela proposals forget-user` removes
  every changeset that one person proposed.
- **There are no new recipients**, and the audit log names a changeset
  without its content.
- **An export is outside erasure.** `rela export --all` writes the
  changesets with their values and proposer names. What is erased later
  stays in an export file made earlier.

rela as the vendor needs no separate DPIA for changesets: they hold the same
data as the entities, in the same place, with bounded retention. An operator
who lets AI clients write proposals about personal data should cover those
writers and their changesets in their own DPIA and processing record.

## Reconcile

`POST /api/v1/_reconcile` answers a sync peer with the count and fingerprint
of a range of elements, or with the elements themselves. An element is a row's address and the hash of the caller's
view of it. The peer is an authenticated principal; everything in its
request body is untrusted.

- **The scope comes from the bound request, never from the body.** Each call
  compiles the row gate and the `visible:` scope from the `acl.Request` the
  request edge bound. The body only narrows the read to types and address
  bounds. A peer learns exactly what it could list through the read API.
- **Hidden rows are absent; hidden fields never reach a hash.** A hidden row
  is in no count, fingerprint or list, so a hidden row and a deleted row look
  the same. A row with a field the caller may not see is hashed from its
  redacted view, so a fingerprint is not an offline oracle for the hidden
  value. A relation counts only when the caller may read both
  ends and both are of the named types.
- **A relation type whose meta the policy can hide is refused** with 422
  `relation_meta_gated`, for every principal. Its element would need the meta
  redaction of the source row, which ranges do not support yet. The error's
  `source.pointer` is `/ranges/<index>`, the index of the refused range, so a
  client can leave that type out and send the rest again (`rela reconcile
  diff`).
- **Nothing is cached.** The answer is one principal's and is built fresh.
- **The work is bounded.** Peer-chosen ranges are the cost attack surface. A
  row gate with a relation predicate costs the whole type per call. A token
  bucket per principal, a slot cap per server and per principal, a 15-second
  deadline, and caps on ranges, type names, listed rows and body size bound
  how often and how much a peer can make the server pay. When the caller has
  a hidden field on a type, any range on it, a fingerprint too, may load and
  redact up to 2000 rows, so one request loads at most 32 times that; the
  slots bound how many requests do so at once. A slot is held while the
  ranges are read, not while the answer is written, so a peer that stops
  reading holds none. A refusal spends no token.
- **A fingerprint is not a commitment.** A writer in scope can craft rows
  whose fingerprints cancel a change. A match is never evidence of integrity
  or authorization.
- **Refusals name the type or the limit.** They are configuration, which is
  not secret. Whether a range answers `too_large` depends on the scope and
  the row count, which the caller may know, and on a database backend that
  is still filling its stored hashes, on whether some are pending. So the
  same range may answer `too_large` and later `ok`; that is no leak.
- **Peers may call it without a browser origin,** like the data routes. A
  request with a cookie keeps the same-origin check.
- **A sync client is an ordinary principal**. rela issues no
  credentials of its own. A machine client authenticates at the identity
  edge like any user: to an OIDC identity proxy, which forwards a
  verified JWT, or to the proxy that sets the principal header. What it
  reads comes from its roles in `acl.yaml`.
- **The gate is keyed on the resolved principal,** as for any caller, so
  each client with its own identity has its own bucket and slots. In header
  mode every caller without the identity header is the one user `unknown`,
  and so shares one bucket and one set of slots. That is intended: give
  each sync client its own identity at the edge to keep them apart.

## Remote pulls (`remotes.yaml`)

A pull copies rows from a source rela into this one. rela
issues no credentials of its own. To the source, the pulling
instance is an ordinary principal: it authenticates at the source's identity
edge with whatever that edge accepts, such as a machine-client token from an
OIDC proxy. The source's `acl.yaml` decides what it reads, and `visible:`
redacts its fields. This section is about the pulling side. See
[Syncing with a remote](remote-sync.md) and
[Two-way sync](remote-sync-two-way.md) for the configuration.

- **The source is untrusted.** A pull treats every answer as input from
  outside: a fetched row must carry the id and type it was asked for, its
  values are checked against the local schema by the entity manager, and a
  row that does not fit is rejected and reported. Answers are capped in size
  (8 MiB for the schema, 4 MiB per entity, 1 MiB per relation), and a pull
  compares at most `max_rows` rows and fetches at most `max_fetch` rows and
  `max_bytes` bytes. Relation fields are checked against the local relation
  type before the write, because the manager's relation writes check only
  the endpoints.
- **The source cannot choose a local id or type.** A pulled entity gets a
  new id from the local type's prefix; the source id lives only in the
  mapped `external_ref` property, whose system belongs to one remote. The
  mapping, written by the operator, decides the local type and the fields.
  A mapped type cannot be faced or take its id from a property, and a
  source row with a face is not pulled.
- **A pull writes as the principal that runs it.** A pull by hand runs as
  the CLI user (or `--run-as`). A scheduled pull runs as the remote's
  `run_as`, or as `system:scheduler`, as a scheduled task does. There is no
  identity per remote. Every write goes through the entity manager under
  that principal, so `acl.yaml` decides what it may create, update and
  delete, and the audit log records each write and each refused write with
  the triggered-by label `remote:<name>`. The `external_ref` property
  records which source row a local row came from. Partial updates name only
  the mapped fields, so a field the pull does not own is never overwritten.
  The pull reads the local rows it compares without the read gate, as a
  write-prep read; the manager still authorizes every write.
- **A mass delete needs a person.** "Gone" means the source no longer lists
  the row to this instance's principal. A deleted row and a hidden row look
  the same, as the ACL requires, so a revoked role, a narrowed `acl.yaml`, or
  a token that expired or was revoked makes every row in scope look gone at
  once. A 401 or 403 from the source fails the pull. A run also holds every
  detach and delete when more than `max_gone` linked rows (default 10) are
  gone, or when a type it linked rows of is empty on either side. The guard
  counts the deletes of the last 24 hours in both directions, so a side
  that drops a few rows per run cannot delete in bulk over a day. Only the
  deletes and detaches wait; the operator confirms them with `rela remote
  pull <name> --allow-gone N`. `on_gone: detach` is the default;
  `on_gone: delete` never deletes an entity with local relations, and on a
  remote without `push` never one with a mapped field edited locally or
  that existed before the pull adopted it. On a remote with `push`, a row
  that existed before the pull adopted it is deleted like any other linked
  row; a row edited here since the last sync follows the conflict rule.
  Every delete is logged with the run id.
  The edit check and the delete are two calls, so an edit saved between
  them is lost with the entity; the window is one write long.
- **A delete sent to the remote is conditional.** With `send_deletes` the
  run fetches the remote row, compares it with the last agreed values, and
  sends `DELETE` with `If-Match` on the fetched ETag. The remote's ACL
  decides whether the push principal may delete. The ETag covers only what
  that principal may see, so a change to a field hidden from it before the
  fetch does not stop the delete. The remote checks the stored row again in
  the transaction that deletes it, so any write after the compare, hidden
  field or not, makes the delete a 412. A 412 reveals no field value.
- **The credential stays out of config and scripts.** `remotes.yaml` names
  where the token comes from: an environment variable whose name starts with
  `REMOTE_CREDENTIAL_`, an absolute path to a file whose name starts with
  `remote_credential.` (a symlink must lead to a file with such a name, and
  a file with more than one hard link is refused), or a global secret whose
  name starts with
  `remote_credential.` (`.rela/secrets.yaml`, the systemd credential, or the
  desktop keychain). The marked name is what lets the value leave the
  machine: whoever edits `remotes.yaml` chooses the URL, so a source it could
  name freely would send `RELA_DATABASE_URL` or the token key there. The
  token never appears in `remotes.yaml` or on a command line. No Lua script can be granted a
  `remote_credential.` secret. Every other config refuses a remote
  credential: `subscriptions.yaml`, `connections.yaml`, `flows.yaml` webhooks
  and every `capabilities.secrets` list refuse a `remote_credential.` secret,
  and `ai.yaml` `api_key_env` and `mail.yaml` `password_env` refuse a
  `REMOTE_CREDENTIAL_` variable. No external command rela starts inherits a
  `REMOTE_CREDENTIAL_` variable. So of the config files, only `remotes.yaml`
  sends a remote credential. `rela reconcile diff --token-env` and
  `--token-file` take any name, because the operator types them on the
  command line. This holds for config that cannot run code. A configured
  command (`commands:`, a transform, an attachment scanner) runs an
  operator's program, which can read `.rela/secrets.yaml` or a credential
  file like any other file it can reach. It goes only to the configured
  URL, and errors and logs name its source, never its value. Plain http is
  refused to a host that is not loopback unless `allow_insecure_http` is
  set, and redirects are never followed.
- **No HTTP inside a store transaction.** A pull fetches a row first and
  writes it after, each write a separate call to the entity manager. A slow
  source holds no lock on the store. One pull of a remote runs at a time: the
  scheduled pull and `rela remote pull` share a run lock in the scheduler
  state.
- **A local delete wins.** A pulled row deleted locally is not recreated,
  also after the source stops listing it for a while.
- **The ledger outlives no row.** The per-remote ledger in the state store
  keeps, for a row deleted here, only its source address and local id; the
  next pull clears its field digests. The ledger of a remote removed from
  `remotes.yaml` is deleted at the next pull and when the scheduler starts.
- **Read rules do not travel.** The source's `acl.yaml` decides what this
  instance may read, not who may read the rows here. A pulled row is read
  under the local type's rules, so an operator who maps a type gives it read
  rules at least as strict as the source's rules for those rows.

### Pushes (`push: true`)

A remote with `push: true` also sends local changes to the remote after each
pull.

- **No new credential and no new trust.** The push uses the pull's
  credential and writes through the remote's normal write API, as the same
  principal. The remote's `acl.yaml` decides what it may create and update,
  its entity manager validates and audits each write, and its uniform 404
  hides rows the principal cannot read. A push cannot do anything that
  principal could not do with a REST client.
- **The push reads through this project's read gate.** It reads the local
  rows of the mapped types as the principal it runs as, as the pull does.
  A row that principal cannot read is not pushed and not
  named in the report; a field withheld by `visible:` is not sent. Within
  that, the mapped `fields` of the rows that meet `share` leave the project.
  `share` reads the row only, so a related row's state cannot change what
  is shared.
- **A remote change is never overwritten.** Every update carries `If-Match`
  with the version the run last saw. A 412 makes the run fetch and merge the
  row, then send once more; a second 412 waits for the next run. A field both
  sides changed is held, and written on neither side.
- **The remote picks every id.** A create sends no id. The run checks that
  the answer names a new row of the type it asked for, then records the
  mapping in its own ledger and the remote id in the local `external_ref`.
  Only the driving side writes the mapping.
- **A refusal is never retried as is.** A 400, 403, 409 or 422 holds the row
  on the conflict list with the remote's reason, stripped of control
  characters and capped at 512 bytes. A 401 fails the run; a 429 or 503
  stops it. A create whose outcome is unknown is held as `uncertain` and is
  not sent again until a person resolves it.
- **No echo, no write amplification.** A pushed value becomes the merge base,
  so the pull that fetches it back writes nothing. A run with no new edits
  writes no row and no audit record on either side.
- **The conflict list is operator state.** It keeps remote values (up to
  16 KiB per entry) and local ids outside the graph, in the state store, and
  is read with `rela remote conflicts`, not through `acl.yaml`. A surface
  that shows it to other people must gate each entry by that reader's access
  to the local row and field, as the Remotes page does (see
  [Remote sync page](#remote-sync-page-remotesync)). Resolving takes the
  run lock and only moves the merge base. After `rela remote resolve`, the
  sync that follows writes through the normal write path as the person who
  resolved; after the Remotes page, the next scheduled pull writes as the
  remote's `run_as`.
- **Conflict rules trust a clock only within bounds.** Under `latest`, the
  side that changed a row last wins a field both sides changed. The times
  come from the remote's `_updated` and the local row, so a remote that
  lies about its clock can win every such field. A time is used only when
  it lies no more than `max_clock_skew` (default 5m) in the future and no
  more than `max_clock_skew` before the row's last sync; equal times, a withheld time and a time that
  does not parse hold the field instead. A remote whose principal sees a
  hidden field gets no `_updated`, so `latest` holds rather than learning
  when the hidden field changed. Use `hold` or `local` for a remote you do
  not trust. `local` and `remote` decide without a clock.
- **The losing value is kept, bounded.** When `latest` overwrites a value,
  the conflict list keeps the value that lost (up to 16 KiB), so a person
  can restore it. It is removed by `rela remote
  resolve --dismiss`, when the row is no longer linked, with the remote, by
  `rela history-purge` of the entity, and at the first sync after
  `superseded_retention` (per remote, default 30 days). With
  `superseded_retention: 0` the losing local value is not stored; the entry
  keeps only its digest.
- **Relations are pushed only when nothing on them is hidden.** A local
  relation is sent when both of its ends are linked rows the run's
  principal may read, and its type has no relation-meta `visible:` grant.
  A gated type is not pushed at all, and the run reports it once, because a
  merge cannot tell a hidden meta key from an absent one. Meta is merged
  three-way under the same rules, and every update carries `If-Match`. The
  relation body is never pushed.
- **Deletes are not pushed.**

## Presence

Presence shows who has an entity open. A client joins by
subscribing to `/api/v1/{plural}/{id}/_presence` on the live event stream;
`GET` on that path lists the other viewers. The data lives in memory on one
server process and is gone when the server restarts or reloads its
configuration.

- **The disclosure is accepted.** Anyone who can read an entity on a face
  learns which users have that face open now, or had it open in the last 15
  seconds, and since when. There is no history beyond those 15 seconds.
- **A plain `GET` is a one-way view.** It lists the viewers without adding the
  caller, so a reader can watch who opens an entity without being seen. This
  is part of the accepted disclosure: it shows no more than a viewer list
  that includes the reader would.
- **Presence is keyed by the resolved face.** Two readers of different faces
  of one entity do not see each other, so a reader of a published face never
  learns who has the draft open. On a type with faces, a bare id is a 422
  `face_required`, as for a write, and only after the read gate admitted the
  entity.
- **Hidden means nonexistent.** The `GET` resolves the entity through the
  same gate as the entity `GET`, so a hidden, absent or wrong-plural entity,
  or a malformed address, gets the same 404 body. A subscription that gets a
  404 is not recorded, and a presence change on an entity it cannot read
  never sends it a frame: the server re-checks only the subscriptions on the
  face whose viewers changed.
- **The stream's principal is fixed for the connection.** A viewer is shown
  with the identity that opened the stream, as every live-view frame is
  computed for it (see "Live views reveal what polling the GET would").
  Presence makes this existing property visible to other readers; it adds no
  new access.
- **Revocation takes effect when that subscription is next checked.** A
  change to membership or access re-checks every subscription. A viewer who
  lost read access gets a 404 on that check and leaves at once, with no grace
  period. A check that does not finish in time also removes the viewer at
  once; the next successful check adds them back. Under load a round checks
  at most 256 subscriptions and skips the rest. A skipped subscription keeps
  its place in the list until its check runs. Its check is queued for the
  next tick of the 500 ms clock, with no further write needed, and each tick
  checks up to 256 queued subscriptions. With no other change, n skipped
  subscriptions are all checked within ceil(n/256) ticks, and the list
  reflects a revocation one tick after its check.
- **The anonymous principal never joins.** All unauthenticated callers share
  it, so it would name nobody.

## Realtime channel routes

The channel routes under `/api/v1/{plural}/{id}/_channels`
follow the row-level rule. The channel roles themselves are described in
the realtime guide.

- **Hidden means nonexistent.** A hidden entity, a missing one, an entity of
  another type than the collection, and realtime being off all get the same
  404 body as the entity `GET`. The channel service resolves the entity
  through the gated reader before it reads any channel.
- **A ref is not an existence oracle.** A post whose `ref` property names a
  hidden entity gets the same 422 as one naming a missing entity. A page
  serves a ref the reader cannot read as `{"restricted": true}`, without its
  id.
- **A 403 names the rule.** Its `detail` is the `realtime.yaml` path of the
  gate that refused, such as `channel_types.room.read`. That file is
  configuration, which is not a secret. The 403 comes only after the entity
  read passed.
- **Live frames come from the replay, not the client.** A subscription to a
  channel head or a channel list takes its topic only from a successful
  replay of its own `GET`, and loses it on any other answer. A message on a
  channel the subscriber cannot read therefore never re-checks that
  subscription, and sends no frame. A reader who loses access gets one frame,
  and none after that. On that frame the `GET` answers 404 when the entity is
  no longer readable, or 403 `read_denied` when the entity stays readable but
  the channel's `read:` rule no longer admits the reader. A graph write and a
  reload of `realtime.yaml` both re-check every subscription, so a revoked
  reader gets that frame when the change lands, not at the channel's next
  message, whose time it would otherwise learn.
- **Message pages are not live.** A frame only says the head changed; the
  client fetches the messages through the same gated `GET` as any other
  read.

## The inbox

The inbox (`GET /api/v1/_inbox`, MCP `list_inbox`, `rela channel inbox`)
lists the sessions that wait on the caller. It is an aggregate
over many entities, so it follows the rule that gates before it folds.

- **Gate and redact before counting.** The holder query reads only rows
  the caller may read, at the faces and in the world the caller may read,
  and redacts each row before it tests the role property. A property that
  `visible:` hides from the caller therefore matches nobody, as in
  `read_session`. The anchors are read again through the gated, redacted
  header batch, and each channel's `read:` rule is checked before an entry
  is kept.
- **Every derived value is post-gate.** `count`, `truncated` and
  `next_cursor` are computed on the gated list. `truncated` is set only
  when the caller holds a waiting role on more than 20 000 entities they
  can read, so hidden rows never set it.
- **A cursor only positions.** It names a position, never an entry to
  serve, so a cursor from another principal or naming a hidden entity
  serves nothing hidden.
- **The row ceiling counts channels the caller may not see.** When more
  than 20 000 candidate channels match, the inbox answers
  `inbox_too_large` instead of a partial list. The count is taken before
  the channel `read:` rule and the creator's org are checked, and, for a
  creator role, before the anchor's row gate. So it can include channels
  the caller cannot see. What that discloses depends on who controls the
  other candidates:
  - A caller who creates about 20 000 waiting channels of their own can
    bring the count to just under the ceiling. The answer then shows how
    many hidden candidates there are, and it changes when a hidden channel
    enters or leaves a waiting state. It never shows which entity or
    channel that is, and never a property value.
  - A user who may create channels in a waiting state on entities where a
    co-worker holds a waiting role can push the co-worker's inbox to a
    lasting `inbox_too_large` with channels the co-worker cannot read. That
    is an availability risk, not a disclosure. Closing those channels ends
    it.

  Both need about 20 000 channel creations, so rela accepts them. A cap per
  entity would not fix this: it would drop channels from an inbox without
  saying so. The same signal can end an MCP `watch` on `list_inbox` after a
  hidden write. A distinct code keeps the fault diagnosable; a generic 500
  would hide nothing, because the failure itself is the signal.
- **No cache across principals.** Each call computes the inbox for its
  caller, and a `watch` digest is keyed to the caller. The live hub
  shares one inbox computation between the summary and the first page of
  one principal, for one replay round only. The key is the principal and
  the request, so it is never shared across principals or rounds.
- **The summary is the gated first page.** `GET /api/v1/_inbox/summary`
  answers the counts of the inbox's default first page and
  nothing else. It reads the same gated, redacted answer, so a hidden row
  changes none of its counts.
- **Live frames follow the replay rule, on a fixed clock.** An inbox
  subscription gets a frame only when the replay of its `GET`, as the
  subscriber, answers a different hash. What the hub listens to for a
  subscription (its wake set: the principal key, the reader, the channel
  types with a waiting state, and the channels of the gated answer) comes
  only from a 200 replay, never from the client. A change on a channel the
  subscriber cannot read can trigger a replay, but that replay answers the
  same hash, so it sends no frame. Inbox replays run only on grid ticks: the
  first tick of every 2 seconds of wall-clock time (4 seconds with the
  file channel store), the same ticks for every subscription. The slot
  of a tick comes from its time, not from how many ticks ran, so a slow
  round that a hidden change caused does not shift later grid ticks. The
  spacing is fixed at wiring from the channel store, never per request or
  per principal. A change waits in pending for the next grid tick and
  gets no frame of its own. So a hidden change can neither delay nor
  advance the start of the round that frames a visible change, and the
  time of a frame does not reveal the time of a hidden write.
- **The grid fixes when a round starts, not when its frames leave.**
  Frames go out after the whole round, and a hidden change can add
  replays to it (a hidden write in a channel of a waiting type replays
  every inbox with that type). So a subscriber who triggers a visible
  change every grid tick and times the frame can see a longer round.
  That is the same channel as the full round any hidden entity edit
  starts, and rela accepts it.
- **Overflow defers, it does not frame.** An inbox subscription that a
  round has no room (256 replays) or time (10 seconds) for goes into
  pending with no refetch frame, unlike other live paths. Its round may
  have been chosen by a change the subscriber cannot see, so a refetch
  frame would tell them one happened. It frames only when a later replay
  answers a different hash.
- **The safety replay is staggered by principal, not by change.** Every
  inbox subscription with a wake set is replayed once per safety period,
  14 seconds (12 with the file channel store), whatever changed. Each
  principal has a fixed slice from a hash of its identity, so which
  grid tick replays it never depends on a change.

## Read markers

A read marker records how far one reader has read one channel.
Unread counts are derived from it. The realtime guide describes both.

- **Markers are private.** The store reads and writes markers only for the
  reader the request is bound to. The reader comes from the principal,
  never from the request. No route, tool or count shows another reader's
  marker or the time it moved.
- **Gate before count.** The channel list and the head fill `read` only
  for channels the caller passed the read gates for. The inbox gates every
  channel it considers for unread messages first: the anchor's row gate,
  redaction, face and world, and the channel's `read:` rule. Only then does
  it count. A hidden channel has no `read`, is not in `unread_channels`,
  and does not change `unread_count`. The answer is the same as for a
  project without those channels and markers. The counts are computed per
  caller and never cached across principals.
- **A mark on a hidden channel writes nothing.** `PUT .../_read` and
  `mark_read` answer what the head `GET` answers, and store nothing.
  A mark needs read access only.
- **A mark wakes only its own reader.** A moved marker sends a live frame
  only to the same reader's subscriptions. Other principals get no frame
  and no replay, so a mark does not tell them when someone read a channel.
- **The window is cut before the gate.** The inbox looks at no more than
  500 of a caller's markers, chosen before the read gates run. A hidden
  channel on which the caller still holds a marker can take one of those
  slots. With more than 500 markers, a caller could then notice that a
  visible channel drops out, and infer that a channel they once read still
  exists or is active. This needs the caller to have read that channel
  before. It shows no content, no property value and no entity id, so rela
  accepts it. A detached channel never takes a slot.
- **Markers are personal data.** A marker records when a named user read a
  channel. The operator holds it, and it stays until the channel is deleted
  or purged, also after the user entity is deleted. rela has no command
  yet to erase one reader's markers.
- **A reused user id takes over the markers.** A marker belongs to a user
  id and organization. A new principal with the id or login of a deleted
  user sees that user's markers on the channels it can read: which
  channels the previous user read, and how far. Content stays gated. Do
  not reuse ids or logins without erasing the markers first; erasure on
  user deletion is planned.
- **Marks are rate limited apart from posts.** A client cannot flood the
  store with marks, and marks cannot use up the same user's posts.

## Mentions and replies

A message can address a person or an agent by a mention, and a reply
addresses the author of its parent. rela stores one row per
addressed principal, and the inbox lists the unread ones. The realtime
guide describes the syntax and the limits.

- **No feedback to the poster.** A person the poster cannot read is not
  a target. The post resolves each candidate id through the poster's own
  gate, so a hidden person, a missing entity and an entity of another type
  give the same answer. A readable person who can read the channel and one
  who cannot also give the same answer. The poster never learns whether a
  target will see the mention. The limit of 10 targets on a post counts
  only targets the poster can see. On an edit it also counts a kept target
  the editor can no longer see; the editor wrote that id while it was
  visible, so this reveals nothing new.
- **A hidden target is absent from rendered mentions.** A message's
  `mentions` list leaves out a person the reader cannot read: no id, no
  kind, and the span renders as code. The API never tells a reader that an
  id they cannot read is a user entity.
- **Gate at read time, before counting.** A target need not be able to
  read the channel when the message is posted. The inbox gates each row
  when it is read, with the same checks as unread channels: the anchor's
  row gate and redaction, the anchor's face, the channel's `read:` rule
  (named, permission and creator roles), and whether the configuration
  still declares the channel type. Only then does it count.
  `mention_count` is taken after the gate. The answer is the same as for a
  project without the hidden rows. It is computed per caller and never
  cached across principals.
- **Rows are private.** The store lists only rows whose target is the
  caller's own principal key, taken from the bound principal, never from
  the request. An inbox entry carries no message text.
- **The window is cut before the gate.** The inbox looks at the caller's
  2000 newest rows before the gates run, so a hidden row can take a slot.
  With more than 2000 rows, a caller could notice that a visible old entry
  drops out, and infer that some hidden mention or reply exists. This
  needs someone to have addressed the caller. It shows no channel, no
  content and no author, so rela accepts this one-bit channel, as it does
  for the read marker window.
- **Eviction never removes another poster's unread row.** A target keeps
  at most 200 rows per channel. To make room, rela removes the oldest read
  row, else the same poster's oldest unread row, else it skips the new
  row. A flood by one poster therefore cannot erase another poster's
  unread mention. The cost is that a target with 200 unread rows from
  others in one channel gets no new rows there until they read.
- **The wake reaches only the target's own watch.** A post or edit that
  addresses a principal wakes only MCP watches bound to that principal
  key. The replay is gated, and a watch reports a change only when the
  gated answer changes. A mention in a hidden channel therefore causes no
  visible event and no timing signal for anyone else.
- **Mention text can carry prompt injection.** Anyone who may post can
  put text in front of an agent by mentioning its job identity. The text
  reaches the agent only through `read_channel`, under the
  untrusted-content `notice`. A policy that limits who may mention an
  agent is planned.
- **Rows are personal data.** A row records that one principal addressed
  another in a channel. It is shown only to the target, and only while the
  target may read the channel. It goes with the message or the channel.
  Rows are channel-store state outside the graph: no audit record, no
  version and no search.

## Session `run_as` identities

A session in `realtime.yaml` may name a job identity in `session.run_as`,
such as `system:breach-bot`. The outputs of its timer and trigger moves
write as that identity, with tool `realtime`. The realtime guide describes
the key; this section covers what it means for `acl.yaml`.

- **It gets only what `acl.yaml` names.** The identity's roles are its
  `assignments` entry and the `everyone` role. A role conferred by a
  relation (`role_relations`) or by an asserted claim
  (`asserted_role_assignments`) never applies to it: no request carries it.
- **It cannot pass for rela.** The name follows the `--run-as` rules, and
  rela's own identities (`system:realtime`, `system:scheduler`,
  `system:provisioner` and the others in `principal.IsRelaIdentity`) are
  refused. A trigger post therefore never writes with `system:realtime`.
- **Grants are checked when the file loads.** rela refuses a
  `realtime.yaml` whose `run_as` lacks a grant its outputs need: update,
  create, field, option or relation grants. The check runs everywhere the
  file loads, so a reload or an `acl.yaml` change cannot slip an ungranted
  identity in; a hot reload keeps the previous configuration instead.
- **Grants are checked again at the write.** The write path authorizes the
  identity against `acl.yaml` as it is then, with field grants and their
  `when:`. A grant removed after the load makes the output fail.
- **A changed `run_as` writes nothing.** A pending write records the
  identity in force at the move. If the file names another identity when
  the write runs, the outputs fail `run_as_changed`.
- **Templates cannot launder untrusted text.** The outputs of these moves
  cannot read `channel.title` or `message.author`, and a timer's cannot
  read `message.*`. The values they write are literals from the file, a
  trigger's literal props, or session and time values.
- **The audit log names it.** Each write is recorded with `run_as` as the
  user and the session's `triggered_by`.

## What still leaks (deferred)

- **A scoped relation shows whether a target is in scope.** The check of a
  `within:` relation reads ownership from the stored graph, including owning
  edges the caller cannot read. Whether a write is accepted or refused with
  422 therefore tells the caller whether a target is owned by its scope. This
  is the same one-bit channel as the other write-enforced relation rules. The
  refusal names the rule, never an entity.

- **A captured figure crosses principals.** A `capture:` task stores a
  figure computed for its `run_as` on an owner whose readers may read fewer
  rows (see "Records"). A count over rows a reader cannot see becomes
  readable to them. The operator bounds this with the owner's read rule;
  rela does not compare the two.

- **The records owner gate shows that a hidden face exists.** A caller who
  can read some faces of an owner, but not all, gets 404 on the owner's
  records list and aggregate and 403 on append. A caller who reads every
  face gets 200 or 201. The answer therefore tells the caller that the owner
  has a face it cannot read. It shows nothing about that face's name or
  content. Rows belong to the whole family, so the gate must refuse them
  when a face is hidden.
- **Ledger group keys are unique per record type.** A posting whose key
  is already in use answers 409, even when the existing transaction belongs
  to owners the caller cannot read. A caller who may post can learn that a
  key exists. Use keys that reveal nothing on their own. The key is checked
  before the closed period, so a reused key answers 409 whatever its date
  and does not reveal a lock date the caller cannot see.
- **`/api/v1/_position` per-id semantics** — `_position` is gated on
  both scope sources: list scopes share the gated list pipeline, and
  search scopes filter the search result through the read gate before
  computing ordinals, so totals and prev/next always come from the
  principal's visible subset. What remains scoped to the follow-up
  ticket: the per-id gate on the *requested* id and the
  neighbor-disclosure analysis (a visible neighbor's id confirms a
  visible entity, but gap analysis around hidden entities needs its
  own treatment).
- **Local stdio MCP (`rela mcp`)** applies no ACL. It has no
  authentication, so there is no principal to gate for; it runs with the
  operator's own file access. Unlike the CLI, it does not gate writes
  either (see "The `rela` CLI gates writes, not reads"). The **remote** MCP endpoint
  (`rela-server -mcp`) is JWT-authenticated and gated: entity
  and relation reads, `search_entities`, trace and resources all read
  through `GatedReads`. Search drops hits that matched only hidden
  properties. The per-type entity and relation counts are gated too.
  This covers the schema tool, the schema resource, the
  summary prompt and `analyze` with `check: schema`. An entity count is the
  length of the list the caller would get. A relation count includes only
  edges whose two ends the caller may read, at any face. So `analyze`
  reports a type the caller may not read as unused. A count that fails is
  left out of the schema rather than shown as 0, and the summary prompt
  fails. The Lua tools are not offered there at all. These residuals
  remain on the remote endpoint:
  - relation meta values are not field-redacted, the same as
    on every other read path;
  - a write that collides with hidden data reveals that it collides, and
    nothing more. This one bit cannot be closed: the write
    must be refused, and a refused write reads differently from one that
    succeeds. Every surface, the data-entry write path included, keeps the
    refusal to that bit. Three writes carry it:
    - a create or rename that picks a new id which a hidden entity already
      holds fails with a conflict, which confirms that id exists. Rename is
      offered only for types with `id_type: manual`, so generated ids are
      never renamed and the rename conflict exists only for hand-typed ids;
    - `delete_entity` without `cascade` on an entity whose only edges are
      hidden fails with "entity has relations". That shows some hidden
      edge exists, but not how many or to what;
    - a cascade delete refused because of a hidden edge says only that a
      relation blocks it. It names neither the edge's type nor its
      endpoints, and a denied visible edge is reported in its place.
  - An edge is hidden on these paths by the read path's own rule: its head
    must be readable, and the tail of a content-scoped edge must have its
    own face readable. The counts that `delete_entity` and `rename_entity`
    report cover visible edges only; rename's count comes from the write
    path itself, so the CLI reports the same. So do the relation counts
    behind `analyze` with `check: cardinality` or `check: orphans`, and in
    the data-entry analyze view.
  - an edge of an `owning:` relation that clashes with an owning edge to a
    hidden entity is refused with `owning_rule`. That shows some
    hidden owning edge exists. The message is the same for all three clashes,
    so it does not say which one;
  - a write refused by an `enforce: write` validation that uses
    `related(...)` counts edges to hidden entities too, so the
    verdict is the same for every writer. The 422 names the rule and quotes
    its description, never an entity. It shows whether an end the caller can
    read has another edge the rule counts. On a relation create or delete
    that end may be the far end, so the refusal can show that it has an edge
    to an entity the caller cannot see;
  - deleting an owner that owns an entity the caller may not delete fails
    with a 403, on every write path. The denial names the owned entity's type
    but not its id. Nothing is deleted.
  - a delete refused because a realtime channel of a type with
    `on_entity_delete: block` is attached fails with a 409 that names the
    channel type. That shows a channel of that type exists on
    an entity the caller may delete, and nothing more. The type name is
    config, which is not a secret. The check runs after every refusal the
    delete itself would give, so a caller who may not delete never sees the
    409. A face delete counts the whole-entity channels only when the
    caller's last readable face goes, so a hidden face never changes the
    answer. A whole-family delete always counts them. That keeps the
    hidden-face property only because every surface resolves a bare id
    through `visibility.Resolver.WriteTarget` before it deletes; the
    data-entry API refuses a bare id on a faced type as `face_required`. A
    new delete surface that skipped that step would let a channel on a face
    the caller cannot read decide the 409. A block on an entity the delete
    removes through `owning` names the type only, never the owned
    entity's id.
- **Markdown body (`content`) is not field-redacted, on any read path.**
  `visible:` is a **property-values** guard: it omits hidden *property* and
  *relation-meta* values from the wire. It makes no claim over the markdown
  **body** — there are no body-level guards anywhere in rela (the web read
  path and history both serve the full body). A deployment
  that duplicates a hidden property's value into the body (e.g. a rendered
  "summary" line) discloses it to any principal who may row-read the entity.
  Covering the body would be a new cross-path mechanism; it is deliberately
  out of scope.

For threat-modelling purposes today: per-entity GET, write, include,
list, pagination, global-search and the SSE event stream are all read-gated
(the SSE feed per-type, see above); `visible:` property/meta redaction applies
to every data-entry HTTP read body; and `/_search` cannot be used as a
hidden-field oracle. The remaining read-side gaps are
relation meta and the markdown body (never field-redacted,
by design — see above); within the data-entry server every property/meta
read channel a browser or an API client can reach is tight.

## Version history read gating (`history:read`)

The PostgreSQL build's [version history](postgres-backend.md#version-history-time-machine)
is read-gated on the same principles as everything else:

- **Live-entity history** (`GET /api/v1/_history/<type>/<id>` and a specific
  version) is gated by the *same* per-entity read verdict as a plain GET of the
  entity. A principal who cannot read the entity gets a 404 indistinguishable
  from a nonexistent id — history is never a side channel for reading a hidden
  entity's content. Every returned snapshot is run through the same serializer
  redaction as a live read, so `visible:`-denied properties never appear in a
  historical version either. A version names its author and, when the change was
  proposed, the proposer and the changeset id. It does not show the proposer's
  resolved identity or the reviewer who edited the proposal.
- **Deleted-entity history** has no live entity to evaluate a per-entity verdict
  against (the conferring relations are gone), so it is gated on a global named
  permission, **`history:read`**. Grant it via a role's `permissions:` list,
  exactly like the delegate-X permissions:

  ```yaml
  roles:
    auditor:
      permissions: [history:read]
  ```

  Treat `history:read` as an **audit-everything-deleted super-permission**: it
  is global (not per-entity), so a holder can read the surviving history of
  *any* deleted entity of any type — including entities they never had live
  access to. Grant it only to trusted audit/compliance roles. A **non-holder**
  requesting a deleted entity's history gets the same 404 as a nonexistent id,
  so the permission boundary does not itself leak which deleted entities exist.
  On a type with faces the history is per face, and a deleted face also needs
  the face half of the read grant: `history:read` plus `read: [policy@draft]`
  opens the history of a deleted `POL-1@draft`, and `read: [policy@published]`
  alone does not. When other faces of the entity still exist, the caller must
  also be able to read one of them, as for any read of a live entity. A
  deleted face with no recorded history is the same 404.
- **Listing by version tag** (`rela.tagged_entities` in Lua) applies the same
  two rules per row: a live entity is listed when the script may read it, and
  a deleted one only under `history:read` with the face rule above. A row
  that fails is left out, so the list does not reveal that a hidden entity
  was tagged.

### Reading the audit log (`audit:read`)

The data-entry app reads the database audit log in two ways (see
[Audit log](audit-log.md#in-the-web-app)):

- **The Changes tab** of an entity follows the history rules above: the
  same 404 for an entity the caller cannot read, and `history:read` for a
  deleted one. A record that names another entity the caller cannot read now
  is left out, and a record's text keeps only the property names the caller
  sees on every row of the type.
- **The global view** needs **`audit:read`**. It serves every record whole,
  for every entity, deleted ones and refused writes included, so it is a
  super-permission like `history:read`. It is an elevated read: without a
  policy, and under `--read-only`, it is refused even though those modes
  otherwise allow every read. A caller without it gets a 403 that names the
  permission; the route is configuration, not an entity. Each page served
  writes an `audit-read` record.

Limits of the Changes tab, accepted on purpose:

- A deleted entity's list is served under a type only when the log holds
  the record that created it as that type (or renamed or converted it
  into that type). Without that record, only a live entity has a list.
- A record is left out when another entity it names is unreadable *now*.
  If that other id is later reused by an entity the caller can read, the
  old record shows again, naming the new entity's id.
- When a page reads many records the caller may not see, it stops after
  a fixed number of reads and returns a cursor. That cursor is the
  position of a record the caller was not shown, so it tells that such a
  record exists, but nothing about it.
- A relation record written before faces were recorded names no face,
  so it shows on every face of the entity it leaves from.
- A record written before faces were recorded can start a list only for
  an unfaced type. The migration that added faces marked the old create,
  rename and conversion records as starts, but gave them no face, so they
  never start the list of a faced entity. If a faced entity reuses the id
  of an entity deleted before that migration, its Changes tab can show
  the earlier entity's records. Records written after the migration name
  their face and start the list as they should.
- The `face` and `starts` columns of `audit_subjects` index the stored
  record but are not part of its hash. Someone who can write to the
  database could change them to hide records from a Changes tab, and
  `rela audit verify` would not notice. The records themselves stay
  intact and verifiable, and the global view does not use those columns.
- The `audit-read` record of a global view page is written best-effort,
  like other audit records outside a write transaction: if the write
  fails, the page is still served and the failure is logged.

### Historical field redaction fails closed (`history:read-redacted`)

Field-level `visible:` redaction of a *historical* snapshot **fails closed**.
A `visible:` grant can be conditional on the subject entity's own graph state —
`visible: has_relation(entity, 'reviewed-by')` or
`count_relations(entity, 'blocks') > 0`. Evaluating such a grant needs the
entity's edges *as they were when the version was captured*, but the live store
only holds its edges *now*: for a deleted entity there are none, and for a live
entity they may have drifted. Trusting the live store would let a grant that was
DENIED at write time flip OPEN and leak a field that was hidden when the version
was written.

So historical redaction does **not** trust the live store for subject-world
state. Two things change when serializing a snapshot. A grant whose condition
uses `has_relation`, `count_relations` or `related` is denied, also under `not`.
And the effective role set is reduced to **globals-only** — local roles
conferred by live `role_relations` edges and ancestor roles inherited via
`inherit_roles_through` are dropped, because they too come from the live graph
and would otherwise let a role conferred *after* capture reveal a field. To keep
that reduction from silently defaulting to all-visible, a type that any role
gates with `visible:` gets a **type-level closed-world** in history: every field
not affirmatively granted visible by a globally-held role is hidden.

A global role **without** a `visible:` block for the type is such an
affirmative grant, of every field, when it reads the snapshot's type and face.
That is what the same role shows on a live read, and it depends
only on the reader's assignments, never on the subject's graph. History uses
a subset of the reader's live roles and the union only grows with roles, so
this rule never makes a historical version show a reader more than a live read
of the same row would. The face is the one the snapshot records: a role that reads only
`policy@published` shows nothing of a draft snapshot, or of one recorded
without a face. A reader whose only grant on the type was a conferred role
still sees no field. The rule, stated as an invariant:

> A historical version shows a field only if today's `visible:` policy
> affirmatively grants it against inputs that can be safely evaluated. Every
> grant that would need untrusted subject-world state is hidden. Reader-side
> inputs (`current_user`, the roles the reader holds) stay live — so redaction
> is still per-reader, and a reader who gains a role gains historical
> visibility.

This is deliberately conservative: it can **over-redact** (hide a field a reader
could legitimately have seen) but never **under-redact** (leak). A grant that
references a property the frozen record no longer carries (a since-renamed
field) likewise binds Nil and hides the field — a drifted schema over-redacts,
never leaks.

To see the fully un-redacted frozen snapshot, a role must hold the global
**`history:read-redacted`** permission — the field-grained sibling of
`history:read`:

```yaml
roles:
  auditor:
    permissions: [history:read, history:read-redacted]
```

Its semantics are **OVERRIDE**, all-or-nothing like `history:read`: a holder
sees *every* frozen field of a historical snapshot, bypassing field redaction
entirely (the snapshot already contains every field; the reveal just skips the
strip). Grant it only to trusted audit/compliance roles — it exposes fields the
live `visible:` policy would redact. A non-holder always sees the fail-closed
redaction described above.

**Every reveal is audited** (`history-reveal`) *under a configured policy*, so
"who saw which hidden historical values, and when" is answerable after the fact.
With no `acl.yaml` there is nothing to reveal — no field is redacted — so those
reads are not recorded; otherwise every history read in an unconfigured
deployment would log a reveal that revealed nothing. The row names the entity
and the version read, and the principal who read it — it does *not* record the
revealed values, nor which fields were revealed (that list is itself a map of
what the policy hides). Ordinary redacted history reads are **not** recorded:
they disclose nothing this permission governs, and logging them would bury the
privileged reads the row exists to surface. Isolate reveals with `op ==
"history-reveal"`.

**Relation history is governed by the current live world — deliberately unlike
entity history.** Where *entity* history reconstructs the moment of capture and
adds a `history:read-redacted` audit reveal, *relation* history takes a simpler,
stricter stance: a relation's meta is redacted against **today's** `visible:`
policy evaluated against the **live source entity**, and the version's frozen
values are never served on their own terms.

- **Source entity live** → redact per-field against the current policy and the
  live source, exactly as a live relation GET. Reader-side access is live in both
  directions: lose the role that granted a field today and you lose it in history
  too; gain the role and you gain it. (This is the point — being removed from a
  team takes effect on history, not just on live reads. A copy the reader already
  made is a separate matter; rela simply stops *serving* it.)
- **Source entity deleted** → **no meta is served, to anyone.** The thing that
  grants access to a relation's properties is the live relation; once its source
  is gone there is nothing to evaluate current ACL against (and the version row
  stores the source *id*, not its *type*, so the type is unrecoverable — the
  caller-supplied URL `{fromType}` is never trusted, or a principal could spoof a
  type their own role has a favorable grant for). There is deliberately **no
  `history:read-redacted` reveal** for a deleted relation: gone is gone. The
  timeline/attribution metadata (version, op, who, when) still serves — only the
  ACL-governed property values follow this rule.

(The version rows themselves are *retained* — history is append-only, and a
deleted source's relation-version rows persist until an operator runs the audited
`relation-history-purge`. "Not served" is an access guarantee, not an erasure
one; erasure is the separate operator tool. Relation restore reads the raw frozen
meta, never the redacted view — a redacted read-modify-write would erase the
caller's hidden meta on save.)

### Versions written under a former type (scripts only)

A data migration that renames or removes an entity type leaves the earlier
versions under the old type name. The HTTP history API serves only versions of
the type in the URL. The Lua bindings `rela.get_version` and
`rela.version_by_tag` also serve a version of a former type, under these
conditions:

- The schema no longer declares that type. A type that still exists has its
  own permissions, so its versions stay refused.
- The history shows that a data migration changed the type. Up to the type
  change there are only updates, and the type change itself is an update. A
  conversion records a rename, so content converted from another type stays
  refused, even after that type is removed. This holds whether the conversion
  came before or after the migration. After the type change, a rename that
  keeps the type (only the id changes) does not refuse the version; any
  rename before the type change does. A create, delete or purge after the
  version means the id may have belonged to an earlier entity, so the version
  stays refused.
- The version is redacted with the current type's `visible:` grants, as a
  historical subject. A property the current type does not declare is left
  out and listed as redacted.

A version that exists but is refused raises `version_unreadable`. A hidden or
missing entity still answers nil, so the error reveals nothing about entities
the script cannot read.

What this does not cover: a migration that renames a type into one with looser
read grants exposes the earlier versions to the new type's readers. That is by
design, because history is read with today's permissions.

## Version tag permissions (`tag:<ns>`)

A [version tag](postgres-backend.md#version-tags) names one version of an
entity. Setting, moving or deleting one needs `update` on the entity, checked
without naming any field: a tag changes no property, so a role whose field
grants are partial may still tag.

A tag name in a namespace, `ns/name`, also needs the permission `tag:ns` on
that entity. Grant it in a role's `permissions:` list:

```yaml
roles:
  jira-sync:
    read: [ticket]
    update: [ticket]
    permissions: ["tag:sync"]
```

This keeps a connector's tags, such as `sync/jira`, out of reach of users who
can edit the entity. Names without a namespace need only `update`. `rela acl
audit` does not report a `tag:` permission as unused, since the namespace is
chosen by the scripts that tag.

A script or API caller that cannot read the entity gets the same "entity not
found" as for an entity that does not exist. A denied tag write is audited as
`denied-write`; a successful one as `version-tag` or `version-untag`. The
`admin` handle of `rela.bypass_acl` has no tag functions, so a script's tag
writes always pass both checks.

## Command execution gating (`command:*`)

Data-entry [commands](data-entry.md#commands) execute arbitrary shell via
`sh -c`. They have no entity subject to evaluate — a `context: global` command
acts on the project, not a row — so like `history:read` they are gated on
**global named permissions**, declared per command and granted via a role's
`permissions:` list:

```yaml
# app.yaml
commands:
  nightly-export:
    context: global
    script: "./scripts/export.sh"
    permission: "command:nightly-export"
```

```yaml
# acl.yaml
roles:
  operator:
    permissions: [command:nightly-export]
```

The permission name is arbitrary; `command:<id>` is a readable convention, not
a requirement.

**Authorization depends on the policy AND the bind, by design:**

- **`acl.yaml` present** → a command runs only if its `permission:` is set and
  the principal holds it. A command with no `permission:` is **denied**: under a
  configured policy, an ungoverned shell-exec surface is treated as a
  misconfiguration, not as an implicit grant. The bind is irrelevant here.
- **No `acl.yaml`, loopback bind** → every command runs. A local project that
  has not opted into access control behaves exactly as it did before this gating
  existed — the server host is the user's own machine.
- **No `acl.yaml`, non-loopback bind** → command execution is **denied by
  default**, because any client reaching the server could otherwise run an
  arbitrary shell script unauthenticated. The operator restores it either by
  adding an `acl.yaml` (and a `permission:` per command) or by opting in
  explicitly with `--allow-unauthenticated-commands`
  (`RELA_ALLOW_UNAUTHENTICATED_COMMANDS=1`) — for a single-user deployment
  isolated at another layer only. See
  [server-security.md](server-security.md#configured-commands-are-remote-code-execution-by-design).
- **`--read-only`** → every command is denied, whatever the policy or bind says.
  Command execution is not an `acl.WriteRequest`, so `ReadOnlyACL` cannot deny
  it through `AuthorizeWrite`; the wiring site installs a deny authorizer for
  read-only directly. Without that, `--read-only` would not stop a command from
  mutating the project.

The choice among these is made **once at startup** from `(acl.yaml, bind,
--allow-unauthenticated-commands)`, not per request — the bind address is a
deploy-time fact. This is why the read gate alone cannot decide: with no policy,
the per-request read gate answers "permitted" for everything under both the open
and read-only modes, so it cannot distinguish them. The startup decision is the
distinguisher.

Commands the principal cannot execute are filtered out of the command-resolution
API, so their buttons do not render. Treat that as a UI affordance only — the
exec endpoint re-authorizes and 403s independently, and the 403 body never
names the required permission or any policy content.

A running command can be cancelled only by the principal that started it; a
cancel request naming another principal's execution gets the same 404 as an
unknown one, so cancellation cannot be used to probe what else is running.

### What a command permission actually confers

**Command payloads are read-gate scoped in the entity and list contexts.** A
command's stdin JSON leaves the process, so what it carries matters as much as
who may run it. Granting `command:<something>` confers **read access to
whatever that command's context assembles**, not merely the right to run a
script:

| context | what the script receives | scoped by |
| ------- | ------------------------ | --------- |
| `entity` | the entity at the caller-supplied `entity_id`, plus its incident relations | the row gate, the face gate and field redaction on the entity; a relation travels only when both endpoints are readable (a content-scoped tail at its own face), and an outgoing content-scoped edge only with the face the entity is served at |
| `list` | every readable entity of the type of the caller-supplied `list_id`, post-filter | the row gate, the face allowlist and field redaction; the list's own `filters:` run on the redacted rows; the list's query and page scope are not applied |
| `global` | project paths only | n/a |
| `view` | the entry entity plus the entire traversal closure | *not grantable — see below* |

Note the `entity_id` and `list_id` come from the request, not from whatever
page the user was on: `available_on` restricts where a **button appears**, not
what a command may be pointed at. A list-context script receives every row of
the list's type that the principal may read, which can be more than the list
shows. Treat a command grant as "may hand everything the principal can read of this
shape to the script", and scope grants accordingly.

**`context: view` cannot be granted per-command at all.** View commands are
denied outright under any configured `acl.yaml`; `permission:` on a view
command is inert and warns at config load. The difference from the contexts
above is degree, not kind: a view's traversal closure is unbounded by the
config an operator can read, so the blast radius of the grant is not knowable
in advance. Deferred until the traversal is read-gate scoped.

Restore (`POST /api/v1/_history/<type>/<id>/<version>/restore`) is a **write**,
not a read: it is authorized as an ordinary update (or create, if the entity was
deleted) on the restored face (`type@face` on a type with faces), runs the
per-field write gate on exactly the fields that change (so it cannot set or
clear a field the principal lacks write access to), and is audited and
re-versioned like any edit.

Not point-in-time: history read uses the *current* ACL, not the ACL as-of each
version. Reading a live entity's history exposes its **entire** history from
creation — including versions written before the principal gained access, and
content later edited out. If you redact content for compliance, understand that
older versions still hold it; a dedicated version-purge primitive is the
intended follow-up for hard removal.

**Field-visibility caveat for *conditional* `visible:` grants.** A historical
snapshot is field-redacted against the **current** ACL context (the live
relations and roles), not the context as-of the version. For an unconditional
per-type `visible:` grant this is exactly correct. But if a grant is
*conditioned* — on a relation (`visible: has_edge(...)`) or on another property
value — the verdict computed for a snapshot can differ from the entity's verdict
at write time, and for a **deleted** entity (whose conferring relations/roles no
longer resolve) it can under-redact. Until the visibility verdict is frozen at
capture time (a tracked follow-up), a policy that hides fields via *conditional*
grants should not rely on history-read redaction for those fields. Unconditional
per-type `visible:` grants are unaffected.

### Relation history: dual-endpoint gating

Relation version history (the PostgreSQL build versions relation properties and
body too) is read-gated on **both** endpoints: a caller must be able to read the
`from` AND the `to` entity. Gating on the `from` alone would make the `to`
endpoint an existence/content oracle — a principal allowed to read `from` but
denied `to` could enumerate `from`'s outgoing relation histories and learn about
the hidden `to` endpoint.

When part of the relation is gone, the rule is "both endpoints, as far as they
still exist". Every endpoint that still exists keeps its read check, and the
caller must also hold the global `history:read`:

- If the `from` entity lives on but the face the relation hung from was
  deleted, the caller must be able to read the entity, and their read grants
  must cover the deleted face. Entity history applies the same rule to a
  deleted face.
- An endpoint with no stored row at all adds no check of its own. Its type is
  unknown, and the type segment in the URL is never trusted.

Any denial is the same 404 as a nonexistent relation. Restore uses the same
gate.

Relations DO support field-level (`visible:`) redaction — on the
live relation GET and in history. Relation history exposes exactly what a live
relation read exposes, no more, and its history redaction is governed by the
**current live world** against the **live source** (a deleted source serves no
meta at all). See the property-level-redaction section above; the dual-endpoint
gate bounds *which relations' histories* are reachable, and the live-world rule
bounds *which meta fields* within a reachable one.

## Configuration editing (`config:edit`)

`config:edit` is a built-in global permission. It lets a principal use the
in-app [Configure space](data-entry.md#configure-space), which edits
`schema.yaml`, `app.yaml` and the triggers in `flows.yaml`. The space
exists only when `rela-server` runs with `--config-editing`.

Treat `config:edit` as administrator access. A holder reshapes the data model
that every other grant is written against. A save can also run a data
migration, and a migration rewrites records without per-record ACL checks.

Grant it to a role by name:

```yaml
# acl.yaml
roles:
  admin:
    permissions: [config:edit]
```

Three rules keep the grant narrow:

- **It must be named.** A role with `permissions: ["*"]` does not hold
  `config:edit`.
- **A client never holds it.** A client that acts for a user is restricted by
  a ceiling (`client_baselines` / `scope_grants`). That ceiling never passes
  `config:edit` on, whatever the baseline or scopes say. The Configure API
  also refuses any token whose `principal_type` is set to something other
  than `user`, so a client type with no baseline is refused as well.
- **It needs an `acl.yaml`.** Without one, every principal holds every
  permission, so `--config-editing` refuses to start. It also refuses to start
  without an identity source, and the Configure API refuses an unknown
  principal.

A principal without the permission gets 403, and the response names
`config:edit`. This follows the rule that configuration is not secret; only
data is.

The Configure space cannot change `acl.yaml`. It also refuses to rename or
remove an entity type, property, relation or choice option that `acl.yaml`
mentions. Settings that control access stay locked: a transition `guard`,
`permission:` on navigation entries, spaces and dashboard cards, and the
stateful `flows:` section of `flows.yaml`. Change those in the files directly.

A trigger output reads and writes without per-record ACL checks. So the
Configure space judges every trigger it adds or changes against the parsed
`acl.yaml` and the editor's own grants. It refuses a trigger that:

- runs a script, applies a template variant, replaces records or links to
  a fixed record;
- reads a field that a `visible:` grant, client baseline or scope grant
  hides, follows relations in its condition, or follows more than one
  relation in a notify `via`;
- creates a record read more widely than the record that fired it. A role
  or ceiling with a world grant counts as a wider reader;
- writes what a grant decides access by;
- writes what the editor may not write, or what a flow's `outside_edits:`
  locks.

The write rules also apply to the old version of a trigger that is changed
or removed. They apply to the triggers that a created record fires too,
together with the reader rule against the edited trigger's subject. When
the check cannot judge an edit, for example because `acl.yaml` does not
parse, the save is refused. Trigger `script` and `relate` outputs,
`create.template` and `create.if_exists` stay locked.

A trigger fires on writes the editor cannot see, so whether it fired, and
when, can show through the records it writes. That is the same one-bit
signal the rest of the ACL accepts.

## Git sync (`git:sync`)

`git:sync` is a built-in global permission. It lets a principal use the sync
button of the data-entry app (`POST /api/v1/_git/sync`). A sync commits every
pending change in `entities/` and `relations/`, not only the caller's own,
merges the remote and pushes.

Grant it to a role by name:

```yaml
# acl.yaml
roles:
  maintainer:
    permissions: [git:sync]
```

Without the permission the sync gets 403, and the response names `git:sync`.

- **Without an `acl.yaml`** every principal may sync, as every principal may
  already write every entity.
- **With `--read-only`** nobody may sync, whatever `acl.yaml` grants.

A client ceiling passes `git:sync` on to a client acting for a user unless
the ceiling narrows permissions. Only `config:edit` is never delegated.

`GET /api/v1/_git/status` stays open to every signed-in principal. Its
`can_sync` field says whether a sync would be accepted. It lists the paths of
conflicting files only to a principal who may sync; everyone else sees only
that a conflict exists. A failed `POST /api/v1/_git/sync` lists the same
paths.

Resolving a merge conflict is part of a sync, so the conflict routes need
`git:sync` too:

- `GET /api/v1/_conflicts` lists the conflicting files.
- `GET /api/v1/_conflicts/{path}` shows both sides of one file.
- `POST /api/v1/_conflicts/resolve` writes the resolution. It also needs
  `update` on the entity, as an ordinary edit does.

Without `git:sync` these routes answer 403, and the response names the
permission. The app hides its "Resolve conflicts" link from such a principal.

The conflict routes, the status and the sync are also row-gated. A file is
left out of every list, and its detail and resolve answer the same 404 as a
missing file, when it names an entity the principal may not read, or a
relation with such an endpoint. The detail leaves out every property that
`visible:` hides on either side.

The status and the sync fail closed. They list a conflicting path only in
these cases:

- A file under `entities/` or `relations/` that the principal may read. A
  data file without conflict markers, such as one a branch deleted, is judged
  by the row its path names.
- A file under `attachments/<id>/` when the principal may read entity `<id>`.
- A config file: `schema.yaml`, `app.yaml`, `acl.yaml` and the other
  project-root config files, or a file under `scripts/`, `lib/`, `actions/`,
  `validations/`, `migrations/`, `templates/`, `custom/` or `apps/`. The
  configuration is not a secret.

Every other path is left out, because it may name an entity whose existence
is secret.

The store cannot read the values of a file that still has conflict markers.
A read grant through `role_relations` therefore does not match that row: it
is hidden from such a principal until the conflict is resolved, instead of
failing every list of its type. Only the read gate hides such a row. A
`related(...)` check, a uniqueness check or any other query over it still
fails, because treating the row as absent there could allow more.

A resolution writes every property on which the two sides disagree, whichever
side the principal picks. Each of those properties gets the field check of an
ordinary edit. A property that `writable:` makes read-only, or that `visible:`
hides, is refused with 403, as in a `PATCH`.

A validation error never quotes the value it rejects. It names the rule the
value broke, such as the allowed values or the bounds. So a hidden field
with an invalid value does not show its value in a 422 or in a warning.

**Upgrading.** With an `acl.yaml`, nobody may sync after the upgrade until
you grant `git:sync` to the roles that used the sync button or resolved merge
conflicts.

## Remote sync page (`remote:sync`)

`remote:sync` is a built-in global permission. It lets a principal use the
Remotes page of the data-entry app and its routes under `/api/v1/_remotes`: the
status of each remote in `remotes.yaml`, its conflict
list, and the resolve, dismiss and link actions on that list. It is checked
like `git:sync`: without an `acl.yaml` every principal holds it, and with
`--read-only` nobody does.

```yaml
# acl.yaml
roles:
  integrator:
    permissions: [remote:sync]
```

Without the permission every route answers 403 `permission_required`, and
the response names `remote:sync`. The permission names a config-declared
capability, so the 403 is the right answer; remote names, URLs, mapped
types and conflict rules are configuration, which is not a secret.

The conflict list is operator state outside the graph, and the permission
does not make it readable as a whole. Each entry and each count is gated by
the reader's own access, through the same visibility wrappers as every
other read:

- **An entry is shown only when its local row is readable.** The routes
  resolve every row the response names in one batch through the row gate,
  in the request's world. A relation entry needs both endpoints readable.
  A row the reader cannot read is nonexistent: it is left out of the list,
  out of every count, and a POST that names it answers the same 404 as an
  entry that does not exist.
- **A field entry also needs the field.** A field that `visible:` hides
  from the reader hides the entry. For a relation the relation's
  `visible:` grants on its source row decide.
- **Aggregates are computed after the gate.** `total`, the counts by
  reason and the linked-row count are taken over the gated entries, per
  request. Nothing caches them across requests or principals.
- **Taking the remote value and linking are edits.** Taking the remote
  value makes the next pull write the remote's value into the local row, so
  it needs `update` on the row and write access to every field the entry
  names, asked as the write path asks it (`fields:` and `visible:` for an
  entity, the relation's field grants for a relation). Taking the remote
  side of a `remote_deleted` entry makes the next pull delete the row, so it
  needs the right to delete the row instead, asked as the DELETE route asks
  it. For an entity of a faced type it is refused, because the pull deletes
  the whole family by bare id. A link makes the
  next sync merge the remote row into the local one and set its `ref`, so it
  needs the same rights on every field the create sent. Dismissing
  changes only the conflict list. Keeping the local value changes no local
  data, but the next push sends that value to the remote under the remote's
  credential, overwriting the remote's change. That is the decision
  `remote:sync` grants: the value is one the caller can read, and the
  remote's own ACL decides what it accepts. So read access suffices for
  both.
- **The checked fields are the acted-on fields.** The route checks the
  rights before it takes the remote's run lock, so it passes the field set
  it checked. The change is refused if a sync changed the entry's fields in
  between.
  `_actions` on each entry and the POST ask the same question, so a button
  and its route cannot disagree.
- **No secret goes on the wire.** A remote shows where its credential is
  read from (`env`, `file` or `secret`), never the source's name or value.
  A refused or uncertain push shows a structured `cause` and HTTP status,
  never the remote's error text, which may quote the remote's data or echo
  a header. A failure inside the route answers 500 without detail.
- **Each action is audited.** Resolve, dismiss and link record
  `remote-resolve`, `remote-dismiss` and `remote-link` with the principal,
  the remote, the row and the side taken. The audit record carries no
  field value. The CLI commands record the same.
- **No web-triggered sync.** The routes change the conflict list and the
  ledger under the remote's run lock, and never call the remote. The next
  scheduled pull applies the decision as the remote's `run_as`, through the
  entity manager, which authorizes and audits each write again.
- **A browser surface.** Like the git routes, the remote routes are not
  exempt from the same-origin check and are not in the OpenAPI spec. A
  script uses the `rela remote` commands instead.

One residual is accepted. The link route refuses an address that the
ledger already links to some local row, with a 409. To a caller who holds
`remote:sync` this is a one-bit signal that a local row links that remote
address, even when the caller cannot read the local row. The answer names
no local row and carries no local content, and the address is a remote row
id the caller already knows. The permission is for operators of the
integration, so this is accepted rather than hidden behind a uniform 404.

The CLI commands (`rela remote conflicts`, `resolve`, `link`) read the list
as operator state, without the gate. Run them only where the operator may
read every row.

## Saving the settings page (`settings:edit`)

`settings:edit` is a built-in global permission. It lets a principal save
what the data-entry settings page saves. Each of these is one value shared by
every principal:

- the default values that everyone's create forms start with
  (`PUT` or `POST /api/v1/_settings`);
- the color palette (`PUT` or `POST /api/v1/_palette`);
- the logo (`PUT`, `POST` or `DELETE /api/v1/_theme/logo`);
- a theme import, which saves the logo it carries
  (`POST /api/v1/_theme/import`).

Grant it to a role by name:

```yaml
# acl.yaml
roles:
  admin:
    permissions: [settings:edit]
```

- **With an `acl.yaml`,** only a holder may save. Anyone else gets 403, and
  the response names `settings:edit`. Reading the settings, the palette and
  the logo, and exporting a theme, stay open to every signed-in principal.
- **Without an `acl.yaml`,** every principal may save, as before the
  permission existed.
- **A read-only instance** (`--read-only`) refuses every save.

**Upgrading.** With an `acl.yaml`, nobody may save the settings page after
the upgrade until you grant `settings:edit` to the roles that used it.

## Where to read next

- [GUIDE-acl-overview] — operator's overview of the resolver.
- [CON-authorization] — vocabulary and core concept.
- `docs/server-security.md` — the broader `rela-server` threat model
  (CSRF, DNS rebinding, loopback binding, command allowlist).

### Relation write grants across roles

A listed relation grant can widen another role's restriction only when the
role is global and holds the corresponding verb on the source. Creation uses
`create`, removal uses `delete`, and metadata changes use `update`. The source
faces are the ones checked for the edge scope. A row-local role cannot widen
those rights. A failed relation `when:` grants no metadata edits even when it
omits `fields:`. Another eligible role can still grant them.
