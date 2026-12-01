---
id: TKT-K3TM9QV
type: ticket
title: Threat model and security requirements for server-resolved views
kind: docs
priority: high
effort: s
tags: security
status: done
---

## Description

FEAT-QRI3CFR moves grouping, counts, options and writes from the SPA to the
server. This ticket records the threat model and the security requirements for
the new endpoints. POLICY-015 §3 and PROCEDURE-j5mq step 1 require them before
parts 2 (kanban) and 3 (forms) start. It answers Atlas task TASK-VZZSD and
finding 1 of the security review of rela#2096. Slipway has its own threat model
in `docs/threat-model.md` of that repository.

## Terms

- **Row gate**: the ACL-scoped lister. An entity the reader may not read never
  enters the pipeline.
- **Redaction**: `visibility.Redact`. A field hidden by `visible:` or a field
  grant is absent from the entity, not blank.
- **Pipeline order**: row gate, then redact, then group or fold, then cap. The
  gantt handler (`internal/httpapi/gantt_handler.go`) uses this order.
- **Oracle**: a response that differs depending on hidden data, so a reader
  can infer that data.

## Scope

| Endpoint | Ticket | Kind |
| --- | --- | --- |
| `GET /_kanbans/{name}` | TKT-TAFP3AN, TKT-1GCAMI7 | read |
| `POST /_kanbans/{name}/move` | TKT-VPN5X52 | write |
| `POST /_kanbans/{name}/group` | TKT-VPN5X52 | write |
| `GET /_forms/{name}` | TKT-9EOEN5G, TKT-Y7ORJ3L | read |
| list response with `group_by` groups | TKT-EMX2CI0 | read |
| server-side `required_when` on writes | TKT-EF95BAC | write |

All four sit behind the existing session or token authentication of the HTTP
API. Anonymous access is out of scope. Native and TUI clients use the same
endpoints and the same authentication.

## Threats

STRIDE letters: S spoofing, T tampering, R repudiation, I information
disclosure, D denial of service, E elevation of privilege.

### Kanban read

| ID | Threat | Requirement |
| --- | --- | --- |
| K1 | I: a column or swimlane `count` includes hidden cards. | SR-1 |
| K2 | I: a column summary folds a hidden card or a hidden field value. | SR-1 |
| K3 | I: a card's column or swimlane reveals a field the reader cannot see, because the server groups on the stored value. | SR-2 |
| K4 | I: a swimlane exists for a related entity the reader cannot read, which reveals its title or existence. | SR-3 |
| K5 | I: related card values show fields or relations of entities the reader cannot read. | SR-3 |
| K6 | I: a pagination cursor or a per-column total reveals hidden cards. | SR-1, SR-4 |
| K7 | I: allowed moves reveal the targets of hidden relations. | SR-5 |
| K9 | I: the reader's `filter[...]`, search term or `sort` names a hidden field. The set of returned cards or their order then reveals the hidden value. | SR-13 |
| K8 | D: a board with many columns, lanes and cards exhausts memory or CPU. | SR-9 |

### Kanban write

| ID | Threat | Requirement |
| --- | --- | --- |
| M1 | E: a client posts a move the reader may not make. The list of allowed moves is only advice. | SR-6 |
| M2 | I: a move to a hidden target answers differently from a move to a target that does not exist. | SR-6 |
| M3 | T: a group intent fails halfway and leaves partial writes. | SR-7 |
| M4 | S: a cross-site request triggers a move or group. | SR-8 |
| M5 | R: a move cannot be traced to its author. | SR-8 |

### List groups

| ID | Threat | Requirement |
| --- | --- | --- |
| L1 | I: a group `count` or a date bucket includes hidden rows, or groups on a hidden field value. | SR-1, SR-2 |
| L2 | I: an empty enum group or bucket is shown or left out depending on hidden rows. | SR-1 |
| L3 | I: the reader's filter, search or sort on a hidden field reveals its value through the groups. | SR-13 |

### Form write

| ID | Threat | Requirement |
| --- | --- | --- |
| W1 | T: a client skips `required_when` by naming no form in its write, or by naming another form. | SR-14 |

### Form read

| ID | Threat | Requirement |
| --- | --- | --- |
| F1 | I: relation `options` list entities the reader cannot read. | SR-3 |
| F2 | I: `defaults` from user defaults or templates contain hidden values or point at hidden entities. | SR-10 |
| F3 | I: a form for an existing entity carries hidden field values. | SR-2 |
| F4 | I: a condition tree names or compares against a hidden field, which reveals its value through the visible result. | SR-11 |
| F5 | E: create targets and affordances offer types or faces the reader may not create. | SR-5 |

### Cross-cutting

| ID | Threat | Requirement |
| --- | --- | --- |
| X1 | I: an unknown view name and a forbidden view name give different answers. | SR-4 |
| X2 | I: a shared cache serves one reader's resolved view to another. | SR-12 |
| X3 | I: a request for a non-default world (content state) reads faces the reader has no grant for. | SR-1 |

## Security requirements

1. **SR-1 Gate before fold.** Every count, total, summary and group runs over
   the row-gated, redacted entity set, in the pipeline order. This holds for
   every world the request names.
2. **SR-2 Group on redacted values.** Grouping and form values read the
   redacted entity. A card whose group field is hidden goes to the column for
   "no value". It is never placed by its stored value.
3. **SR-3 Related data through the gate.** Swimlanes, related card values and
   relation options come only from entities the reader may read, and only over
   relations the reader may read (`FilterRelations`). A card whose lane target
   is hidden goes to the "no value" lane.
4. **SR-4 No oracles.** Cursors carry no hidden values and are bound to the
   principal. Unknown and forbidden view names give the same 404.
5. **SR-5 Affordances per principal.** Allowed moves, create targets and
   affordances are computed for the requesting principal from write grants,
   relation grants, faces and transition guards. They never list a hidden
   target.
6. **SR-6 Writes are checked again.** `move` and `group` turn into writes
   through `entitymanager` as the requesting principal. Every ACL check and
   transition guard runs again at write time. A hidden target gets the same
   error as a target that does not exist.
7. **SR-7 Atomic intents.** A `group` intent commits all its writes or none.
   Triggers keep their own ACL setting; the intent adds no bypass.
8. **SR-8 Same write protection as PATCH.** The POST endpoints use the same
   authentication, CSRF or same-origin check and audit record as the existing
   write endpoints, with the principal recorded.
9. **SR-9 Bounded work.** Each response has a page size per column, a cap on
   columns and lanes, and a budget test, like the gantt `MaxNodes`.
10. **SR-10 Defaults are filtered.** Defaults are resolved for the reader. A
    default that names a hidden entity or a hidden field is dropped.
11. **SR-11 Conditions see only visible fields.** A condition tree sent to the
    client references only fields the reader can see, and carries no hidden
    values. Conditions on hidden fields are evaluated on the server.
12. **SR-12 No shared caching.** Responses carry `Cache-Control: private,
    no-store` or the header the other v1 endpoints use.
13. **SR-13 Reader filters see only visible fields.** The reader's `filter[...]`,
    search term and `sort` on the kanban and list endpoints may use only fields
    the reader can see. `filter[...]` and `sort` go through the same field check as the list
    pipeline (`internal/httpapi/listfieldgate.go`); the search term uses the
    field-scoped search (`visibility.SearchScoped`). A filter or sort on a
    hidden field is refused with 400 `property_not_visible`, as in the list
    pipeline; the refusal does not depend on the rows.
14. **SR-14 `required_when` does not depend on the client.** The server checks
    `required_when` on every create and update of the type, also when the
    request names no form. Naming a form can add checks, never remove them.
    When forms for one type disagree, the check fails closed: the field is
    required if any applicable form requires it.

## Verification

Each implementation ticket adds an ACL test per requirement it touches: a
hidden card, a hidden field, a hidden related entity and a hidden relation.
The test shows that the value does not reach the response, the count or the
error. The security review of each pull request checks these requirements.
