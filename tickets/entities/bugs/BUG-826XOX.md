---
id: BUG-826XOX
type: bug
title: 'Relation write grants narrow when a role with a relations: block is added'
description: 'RelationVerdicts let a role that lists no grant for a relation type contribute nothing to create and remove (and to meta when its block omitted the type), so adding a role with a restricting relations: block narrowed relation writes another role allowed.'
priority: medium
why1: relationVerdicts folded only roles that list a grant for the relation type; a global role holding create or delete on the source contributed nothing once another role opted the type in.
why2: BUG-Y5UF3K added the blockless-role union for fields, visible, options and relation meta, but scoped relation create, remove and meta writes out to keep that change small.
why3: The relation fold lives in its own accumulator with its own opt-in rule, so the field-side union did not reach it and needed a separate verb mapping.
why4: MEAS-ROLE-UNION-MONOTONIC covered field verdicts and relation meta visibility only; no property test exercised relation write verdicts over role combinations.
why5: Monotonicity was enforced per dimension by hand rather than by one shared rule and one test harness that every verdict dimension must pass.
prevention: TestRelationUnion_Monotonic extends MEAS-ROLE-UNION-MONOTONIC to relation create, remove and meta writes over every subset of a role pool, for conditional and unconditional verdicts. A new verdict dimension should be added to a monotonicity property test in the same change.
started: "2026-11-27"
completed: "2026-11-30"
status: done
---

## Description

`RelationVerdicts` (internal/affordances/resolver.go, relation_accum.go) opts a
relation type in as soon as one role on the row declares a `relations:` grant
for it. A role without such a grant adds nothing, even when it may update the
source type. So gaining a conferred role with a `relations:` block can stop a
principal creating or removing an edge, or writing its meta, that another of its
roles allowed.

BUG-Y5UF3K fixed the same narrowing for `visible:`, `fields:`, `options:` and
relation meta visibility. This is the write-side remainder.

## Expected

The union rule from BUG-Y5UF3K: a global role without a `relations:` grant for
the relation type contributes create when it holds `create` on the source type
and face, remove when it holds `delete`, and every meta field when it holds
`update`.

## Threat model

**Asset.** Relation writes from a source row: creating an edge, removing an
edge, and writing an edge's meta keys. The affordance verdict
(`PolicyResolver.RelationVerdicts` and `UnconditionalRelationVerdicts`) is one
of two conjunctive gates. The other is the base ACL write gate
(`acl.Request.authorizeRelationWrite`), which needs `create`, `delete` or
`update` on the source type from a global role, or a `relation_grants:`
permission. This change touches only the affordance verdict. The base gate is
unchanged, so no principal gains a write the base gate refuses.

**Consumers.** The data-entry API: the `_relations` affordance map
(`computeRelationAffordances`), the relation write gate
(`outgoingRelationVerdicts`, including the per-face intersection for
identity-scoped relations from a faced source), the remotes gate and the LLM
action path. The entitymanager relation meta gate
(`WriteGate.CheckRelationMetaWrite`, called from `relation_meta_gate.go` for
meta writes, order moves and renumbers) reads the same verdicts on every
transport that writes through entitymanager, MCP on rela-server included.
CalDAV is a later consumer and inherits whatever this computes.

**Who gains.** A principal holding role A, which declares no grant for relation
type R on the source type (no `relations:` block for the type, or a block that
does not list R), together with role B, which restricts R. Today B narrows A.
After the fix A contributes create on R when A holds `create` on the source type
and face, remove when A holds `delete`, and every meta key when A holds
`update`. That is exactly what A gives when held alone, so the result is the
union of what each role gives on its own (DEC-RG878).

**Who loses.** A role held alone yields the same verdict as before, because the
lift applies only to relation types another role opted in. A role that declares
a grant for R contributes what that grant says, as before. A grant whose `when:`
fails contributes nothing, as before. The one narrowing is the meta lift by a
role conferred on the row, and by a role that holds the verb on some faces only
(see "Global roles only" and "Faces"). Both fail closed.

**Fail direction.** The lift is gated on the role holding the operation's own
verb on the source type, on the faces the write gate asks about, through `acl.Request.RoleGrantsVerbOnFace`,
which clamps through `roleFor` and applies the client ceiling. A role holding no
write verb (for example `everyone` with read only) lifts nothing, so a
restriction is not voided by an unrelated read role. Gating create on `update`
instead, as the ticket text suggested, would be wrong both ways: it would let an
update-only role lift create, and it would let a restriction remove create from
a role that holds create but not update.

**Residual.** A role that may write R only through a `relation_grants:`
permission (no source-type verb) still lifts nothing, so such a principal can
still be narrowed by a restricting role. This fails closed and is tracked in
BUG-AW2HFB5. A failing `when:` grant with no meta `fields:` list needs a policy
decision and is left as it was (BUG-RFQ83LV). A passing grant that a role lists
still counts when the role is conferred or holds no verb, so such a role can
cancel a global role's restriction. That predates this fix and is tracked in
BUG-J788RRX.

**Global roles only.** The relation write gate counts global roles only, so a
role conferred on the source cannot write its edges alone. If it could lift,
conferring it would cancel a global role's restriction, which neither role
allows alone. So only global roles lift create, remove and meta. Before this fix
a conferred role with `update` lifted every meta key; that lift is removed. This
narrows one case, which fails closed: a principal whose global role restricts
meta keys and whose conferred role has no `relations:` block can no longer write
the restricted keys. No existing test or project policy relies on it.

**Faces.** A lift asks what the write gate asks (`relationWriteSubject`). An
identity-scoped edge belongs to the whole entity, so the gate asks for the verb
on every face the source type declares, and so does the lift, on every row. A
content-scoped edge belongs to one face, so a conditional verdict asks about the
row's face. `UnconditionalRelationVerdicts` stands in for faces the caller
cannot read, so it asks about every declared face for both scopes. Without this,
a role holding create on drafts only could lift create on a draft row while a
second role satisfied the gate on the other faces. This also closes the same gap
in the existing meta lift.

## Code review

A code review and a security review found that a conditional lift on a faced
source asked about the row's face only, while the gate asks about every face for
an identity-scoped edge (fixed, see "Faces"). They also found the pre-existing
listed-grant case, filed as BUG-J788RRX. Minor findings applied: an upper-bound
check in the monotonicity test, the DELETE half of the data-entry test, face
lookups by name in tests.

## Design review

go-architect reviewed the plan: approve with changes. Accepted: lift create and
remove from global roles only (significant); in unconditional verdicts ask about
every declared face (significant); defer `relation_grants:` holders with a
pinning test (minor); document that a `relations:` block closes only the types
it lists (minor); test each listed case that lifts nothing (nit). The reviewer
found no second defensible reading of a block that omits a relation type: alone
it leaves the type open, so lifting is what the union requires.
