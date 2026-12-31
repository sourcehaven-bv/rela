---
id: PLAN-9UZBDXS
type: planning-checklist
title: 'Planning: A create form can start a relation at the signed-in user'
started: "2026-12-24"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the issue fixes the behaviour and the assign code sets the pattern)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: this is rela configuration)
- [x] Checked codebase for similar patterns or reusable code: `assign_handler.go` and its `$user` lookup
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific)
- [x] Reviewed relevant rela concepts for prior art

## Approach checks

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered: resolving `$user` in the browser is rejected, because the login is not an entity id under `principal_property`
- [x] Dependencies identified (packages, APIs, types)

## Security Considerations

- [x] Input sources identified: the form key in the request; the default in app.yaml
- [x] Input validation approach defined: the key is looked up in the config, the default is checked at load
- [x] Security-sensitive operations identified: the lookup of an entity for the caller
- [x] Error handling doesn't leak sensitive information

## Test Plan checks

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined: tests go through the router with a bound identity

## Risk Assessment

- [x] Technical risks assessed: an older web form; see the wire marker
- [x] Security risks assessed (see the threat model)
- [x] Effort estimated: m

## Documentation Planning

- [x] User-facing docs identified: GUIDE-data-entry, Relation Fields; written when rela-deck reads the key
- [x] Docs-checklist will be created when entering implementation

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-Z1VC4DR, RR-W7DKZZ3, RR-A6C5FYN, RR-3PR8VZ4, RR-DTPZMQB, RR-Q33YD4G

# Plan

## Scope

In rela:

1. A relation field in a form takes `default:`, an entity id or `$user`.
2. `GET /api/v1/_assign?form=<id>` answers the resolved defaults of a form.
3. `quick_entry` on the wire (`pkg/apiwire/v1`) carries `targets`, a list of
   `{prefix, form, list}`, for rela-deck to fill. The guide documents the config
   once rela-deck reads it.

In rela-deck, in its own pull request, after the pin moves: the form applies
the defaults, `ui.deck.quick_entry.targets` is parsed and checked, and the
palette creates items and lists pages, lists and actions.

Not in scope: parsing dates, people or labels; defaults on an edit form.

## Approach

- `FormRelation.Default string`. Load checks, in `checkRelationDefaults`:
  refused on an incoming relation (inferred direction included), on two fields
  with the same relation, and for an id with a face. `target` is refused
  because it only has a meaning on a page assign. The web form ignores the
  default of an edit form, as for a property field; the endpoint does not look
  at the mode.
- The server resolves the default, not the browser. The browser knows the
  login from `/_me`, which is not an entity id when the policy uses
  `principal_property`. `assignUserPeer` already does this right.
- The endpoint reuses `assignUserPeer` and the answer shape of a list assign, so
  the web form can use its existing prefill code.
- A default is a suggestion. When it cannot be resolved, the relation is left
  out and the form still opens. This covers: no user entity, an entity the
  caller cannot read, a deleted entity, and an entity of a type the relation
  does not accept.
- A failed read of a fixed id is a 500, not an empty default. For `$user` the
  shared resolver logs a failed row read and answers "not found", so the
  default is left out. A missing identity or a failed access check is an error
  for both.
- World: `$user` resolves in the default world, a fixed id at any readable
  face, as the create path does.
- Order in the web form: form default, template, list assign, query parameter.
- POST with `form` answers 400. A form default is never written to a stored
  row.
- On the wire a relation field has only `has_default: true`. The current web
  form would use a raw `$user` as an id.
- `quick_entry.form` and `.list` stay on the wire. With `targets` they carry
  the first target, so an older web client still works.

## Threat model

| Threat | Handling |
| --- | --- |
| A caller learns that an entity exists: a fixed id in a default they cannot read | The relation is left out. The id itself is config, which is not secret; whether it exists is not told: unreadable and missing answer the same. |
| The access check itself fails: a stored fixed id gives a 500, a missing one a 200 | Accepted. It needs a server fault at that moment, and the caller cannot choose the id: config names it. |
| A caller learns the title or type of a hidden entity | The peer passes the row gate (`readableTypes`, `inWorld`) before it is answered. Only id and type are answered. |
| Acting as another user through `$user` | The identity is the one bound at the request edge. No request field names a user. |
| A raw login becomes a link target when the mapping fails | `assignUserPeer` answers no peer then. Tested. |
| A default gets around a create or relation check | The endpoint writes nothing. The create goes through the normal create path with all its checks. |
| A request names an arbitrary form | The key is looked up in the config. Unknown gives 404 naming the key; config names are not secret. |
| Cost | At most one lookup per relation in the form. The count is set by config, not by the request. |
| A cached answer shown to another user | Checked: the answer needs the same cache headers as a list assign. |

## Test plan

- Validation: outgoing with id and `$user` passes; incoming, `target`
  and an id with a face are refused; the same inside a wizard step.
- Endpoint: resolves `$user` and a fixed id; leaves out unknown user, hidden
  user entity, hidden and missing fixed id (same answer), wrong type; reads
  relations in steps; unknown form 404; form with no defaults answers 200 and
  no relations; two sources named 400; POST 400.
- Wire: a field with a default serializes `has_default` and not the value.
