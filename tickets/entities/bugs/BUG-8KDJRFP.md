---
id: BUG-8KDJRFP
type: bug
title: 'Validation on faced types: one finding per face and related() never runs'
description: Rules about an entity's links report each faced entity once per face without naming the face; related() conditions skip faced rows.
priority: high
why1: validator.loadCandidates and analysis.RunValidations read AllFaces and validation.CheckRule judges each face row on its own; ruleTraversals refuses related() on any row with a face.
why2: TKT-4Y6CMV made per-face checking the only mode so that no face goes unchecked; a rule has no way to say it is about the entity rather than one face.
why3: The related() refusal predates the rule that conditions follow identity-scoped relations only; with that rule the per-id answer is right for every face but the refusal stayed.
why4: 'Faces were added to validation one surface at a time; the duplicate was documented with faces: as the workaround instead of being fixed and the MCP result drops the face field.'
why5: No test runs a relation rule over a faced type with a default world and asserts one finding per entity on every surface.
prevention: 'Rules now say whether they judge a face or an entity (per: face | entity), and every surface prints the face it judged, so a per-face duplicate is visible. AM-validation-per-entity-faced pins the reproduction end to end. A related() rule that cannot run reports a load error on every surface (PR 361).'
started: "2026-12-12"
completed: "2026-12-12"
status: review
---

## Description

On a type with content states (faces), `rela analyze validations`, `rela
validate` and the MCP `analyze` tool (check `validations`) check every face row
on its own. A rule about the entity's links therefore gives one finding per face
for a single defect, and the output does not say which face. Rules that use
`related(...)` do not run on faced rows at all.

Reproduced on develop with a `procedure` type that has `concept` and `adopted`
faces, `default_world` selecting `[adopted, concept]`, and tasks linked by an
identity-scoped `covers` relation:

1. A Lua rule that reads `rela.get_relations({to = entity.id})`, and a
`relations:` rule with `direction: incoming`, report PROC-2 twice (once per
face). The CLI text and the MCP result show the id only, so the two lines look
identical.
2. `then_condition: "related(entity, 'covered_by', {type = 'task'})"` checks
no faced row: "related(...) cannot be answered on a named face". The rule never
judges a procedure.
3. A finding on a face the reader does not see, such as a concept whose
properties differ from the adopted face, reads as a false positive because the
face is hidden.

`analyze schema` counts faced types correctly (one per entity) since the
families counter; that part of the original report no longer reproduces.

`docs/schema.md` advises `faces: [<face>]` to avoid the duplicates. That skips
every entity that does not have that face, so "every procedure has a task" stops
checking concept-only procedures.

## Expected

- A rule may declare `per: entity`. It is then checked once per entity, on the
face the default world (`default_world`) serves. An entity that world excludes
is checked on its first declared face, so every entity is judged exactly once.
`per: face` (the default) keeps today's behaviour: every face row is checked.
- `related(...)` in a rule condition is answered on faced rows. Conditions
follow identity-scoped relations only, and those edges belong to the whole
entity, so the answer is the same for every face.
- Every surface that lists violations shows the face of a faced row: the CLI
prints `ID@face`, JSON and MCP carry a `face` field.
- `docs/schema.md` recommends `per: entity` for rules about the entity's links.

## Out of scope

- Content-scoped relations in conditions (still a load error).
- The ACL grant path (`affordances.traversalFor`) also refuses faced rows; a
separate ticket.
- Binding stdio MCP, the tracer and Lua reads to the default world
(TKT-PQMBL5).
