# Data entry API reference

`rela-server` serves a REST API for every entity type in your schema. The web
app uses the same API, so anything the app can do, a script can do too.

## Overview

The base path is `/api/v1`. Each entity type is a collection named by its
plural, so the type `task` lives at `/api/v1/tasks`.

| Request | What it does |
| --- | --- |
| `GET /api/v1/{plural}` | List entities of a type, with paging, sorting and filters |
| `POST /api/v1/{plural}` | Create an entity |
| `GET /api/v1/{plural}/{id}` | Read one entity with its properties and relations |
| `PATCH /api/v1/{plural}/{id}` | Change properties, body and relations in one request |
| `DELETE /api/v1/{plural}/{id}` | Delete an entity (answers 204) |
| `GET /api/v1/_search?q=...` | Full-text and structured search across types |
| `GET /api/v1/_schema` | The schema as JSON |
| `GET /api/v1/_analyze` | The validation report, as far as you may read it |
| `GET /api/v1/_documents/{name}[/{id}]` | A rendered document; `format=markdown` answers its Markdown |
| `GET /api/v1/_openapi.json` | An OpenAPI description of the project's API |
| `GET /api/v1/_me` | Who the server thinks you are |
| `GET /api/v1/_events` | Server-sent events for live changes |

A short session:

```bash
curl -X POST localhost:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"properties": {"title": "Write the copy"}}'

curl localhost:8080/api/v1/tasks/TASK-001

curl -X DELETE localhost:8080/api/v1/tasks/TASK-001
```

**Authentication.** By default the server has no sign-in and trusts anyone on
the machine. Behind an identity provider, every request carries a signed
assertion, and the access rules in `acl.yaml` apply to every read and write.
See [Server Security](../server-security.md).

**Errors** are [problem details](https://www.rfc-editor.org/rfc/rfc9457)
(`application/problem+json`). The `type` URL is the stable,
machine-readable code:

```json
{"type": "https://rela.dev/errors/not_found", "title": "Entity not found",
 "status": 404, "instance": "/api/v1/tasks/NOPE"}
```

**Client code.** Generate a
[typed TypeScript client](../typescript-client.md) from `_openapi.json`, feed
it to another code generator, or call the API from the shell with
[restish](../restish.md).

The rest of this page covers the details: the PATCH format, list rows,
validation, concurrency control and the affordance fields that tell a client
which actions it may offer.

## The PATCH request

`PATCH /api/v1/{plural}/{id}` updates an entity's properties, content and
outgoing relations atomically in a single request. The wire format borrows the
JSON:API resource-identifier shape for relation lists. The response is rela's
flat format plus an optional `warnings` array. It does not claim full JSON:API
conformance.

### Wire format

```http
PATCH /api/v1/tickets/TKT-001
Content-Type: application/json

{
  "properties": {"title": "x"},
  "content":    "...",
  "relations": {
    "tagged": {
      "data": [
        {
          "type":       "label",
          "id":         "L-001",
          "meta":       {"weight": 5},
          "meta_unset": ["added_by"],
          "content":    "edge body"
        },
        {"type": "label", "id": "L-002"}
      ]
    },
    "belongs-to": {
      "data": [{"type": "category", "id": "C-001"}]
    }
  }
}
```

All top-level fields are optional. Field absence means "leave alone".

| Field | Semantics |
|---|---|
| `properties` | Map of property names to values. **Upsert**: keys present are merged into existing properties; absent keys are unchanged. |
| `content` | Markdown body. **Upsert**: present (including empty string) replaces; absent leaves alone. |
| `relations` | Map of relation type → desired-state wrapper. See below. |

## Collection rows are content-free

`GET /api/v1/{plural}` and `GET /api/v1/_search` return each row's `id`,
`type`, `_title`, `properties`, relations and affordances, but **not** its
markdown body: `content` is absent from collection rows. A list, kanban or
dashboard renders titles and properties, and shipping every row's body made a
100-row page half a megabyte and the dashboard's count cards tens of megabytes
at 20k entities. On the PostgreSQL backend the bodies never leave
the database — the server reads content-free headers for the whole pipeline
(filter, sort, paginate) and loads bodies only for the rows it serves, only
when asked.

Ask with `include_content=true` (any value `strconv.ParseBool` accepts; anything
else is `false`):

```text
GET /api/v1/tickets?page=1&per_page=25&include_content=true
GET /api/v1/_search?q=type:ticket&include_content=true
```

The per-entity `GET /api/v1/{plural}/{id}`, `_views` and `?include=` peers are
unchanged: they always carry `content`, as do ETags computed over it. A row
whose entity has an empty body looks the same with or without the flag, which
is the reason the field is omitted rather than sent empty.

## Field verdicts on list rows

A list row carries no `_fields` or `_redacted` by default; only per-entity
responses do. `field_verdicts` names the properties whose verdicts each row
should carry, comma-separated, at most 16:

```text
GET /api/v1/todos?field_verdicts=status,flagged
```

Each row then carries `_fields` (sparse, as on a per-entity response) and
`_redacted`, both restricted to the named properties, so they are partial. Names
past the 16th and names that are not properties are ignored. The page answers
them from one batch of verdicts, never one query per row. A list with toggle
columns asks for their properties. The map is a UI hint; a write is authorized
again.

A named property that is a state machine also gives each row `_transitions` for
that property, in the same shape as on a per-entity response. A board asks for
its column property this way to learn, per card, which columns the reader may
move it to. The page evaluates `when:` traversals in one batch per entity type.

A toggle also needs to know whether the state machine of an enum allows the
move. `GET /api/v1/_schema` serves each custom type that declares
`transitions:` with `moves`, the declared edges as value → target values.
Transition labels, help, guards and preconditions stay off the wire.

## Comment counts on list rows

`GET /api/v1/{plural}` accepts `comment_counts=true` (any value
`strconv.ParseBool` accepts; anything else is `false`). Each row then carries
`_comment_count`, the number of comments on that row's face, resolved ones
included. The whole page costs one call to the comment store. If that call
fails, the error is logged and the rows are served without counts.

```text
GET /api/v1/tickets?comment_counts=true
```

The field is absent, not `0`, when it is not served:

- the request did not ask for it;
- commenting is off, or not enabled for the row's type;
- the principal does not hold `comment:read` as a global grant.

The last rule is deliberate. A `comment:read` granted only by a local role (for
example through an ownership relation) is checked per entity, which would cost
one ACL walk per row. Such a principal gets no counts on list rows; the thread
itself is still readable at `/api/v1/_comments/{type}/{id}`.

## Busy channels on list rows

`GET /api/v1/{plural}` accepts `busy=<channel type>`. Each row then carries
`_busy`, the channels of that type on the row whose session is in a state
with status `working`. A kanban card with a `busy:` field, or a list with a
busy column, sends it. Give one type; with several `busy` values only the
first counts.

```text
GET /api/v1/tickets?busy=run
```

```json
{
  "id": "TKT-1",
  "_busy": [
    {
      "type": "run",
      "type_label": "Agent run",
      "state": "planning",
      "label": "Planning",
      "since": "2026-10-29T09:12:03.123Z"
    }
  ]
}
```

`since` is when the session entered the state, in RFC 3339. The client
computes the time in the state from it, so the row does not change as time
passes. `type_label` and `label` are left out when the configuration gives
none, and `name` when the channel has none. Entries are sorted by `since`,
oldest first, then by channel name, so the first entry is the one longest
in its state. A channel is listed only when the principal may read the
row's entity and the channel type's `read` role admits them.

`_busy` is `[]` when no channel of the type is busy on the row. It is
absent when the request did not ask, or when the server cannot answer for
the type: realtime is off, the configuration is degraded, the type is
unknown or has no session or no working state, no row is of a type it
attaches to, or the request has no principal. A store error is logged, and
the rows are served without `_busy`.

The whole page costs one channel-store query, one read of the channels'
entities and one role check, whatever the number of rows. A list path in a
[live subscription](#live-views) may carry `busy`. The server repeats it
after an entity change, so the hash follows `_busy` too. It also repeats it
when a channel of the busy type, on a row of the page, moves its session,
is created, closed, reopened, archived or deleted. A message
that moves no session, an edit, a removal or a typing signal does not
repeat it. A move made in another process is caught by a periodic safety
check, within about 12 seconds with the file channel store and 14 seconds
with a database. Only the rows of the subscribed page are watched, so a
kanban card past the first 100 refreshes on the next entity change or
reload. A list whose page is empty, or whose `_busy` the server could not
answer for a reason above other than a store error, is not repeated on
channel changes or by the safety check, only after an entity change or a
reload. See the busy indicator section of the realtime guide.

## Limiting search results

`GET /api/v1/_search` accepts an optional `limit` (an integer from 1 to 100)
that caps the number of rows returned. The cap applies after the read gate, the
`type` filter and any `sort:` clause, so it counts only rows the caller may see.
Any other value is a `400 invalid_limit`.

For a free-text search with no property filter and no `sort:` clause, the
limit also bounds the search itself: the server stops after `limit` visible
hits instead of reading up to 1000. A `type` parameter keeps this only when
every `type:` clause in the query names that same type. A structured query
that the server hands to the store reads only the requested page. Other
shapes still read and sort every matching row before the cut.

### Pages

A search returns one page. Without `limit` a page holds 1000 rows. `page`
(an integer from 1 to 10000, default 1) selects a later page; any other
value is a `400 invalid_page`. The response `meta` says where the page sits:

- `total`: the number of visible matches. For free text it is a lower
  bound, because free text ranks only its 1000 best hits.
- `page` and `per_page`: the page served and its size.
- `has_more`: a later page holds rows. Read pages until it is false.
- `capped`: free text matched more than 1000 hits and this page reaches
  the 1000th. No page past that hit is served.

```text
GET /api/v1/_search?q=type:ticket&page=2
```

```text
GET /api/v1/_search?q=type:ticket,feature sort:modified:desc&limit=8
```

The editor's `@` mention menu uses this form to list recently modified entities.

### Counting hits by group

`group_by=<property>` adds a count of the hits per value of one property to
`meta.groups`, as a dashboard breakdown draws it. It counts every hit, not
only the served page, so pair it with `limit=1` when only the counts matter.
Each group has a `key` (`{"<property>": value}`, null for hits without a
value) and a `total`. An enum groups in its declared order when every hit is
of one type; otherwise the group with the most hits comes first. Hits without
a value come last.

A structured query over a stored text-like property you may read on every
hit, with at most 200 values per type, is counted in the store. A free text
search counts the hits within its relevance cap, as `meta.total` does. Any
other query counts at most 20,000 hits and answers `422 group_too_large`
above that. A property no type declares is a `400 invalid_group`. A hit whose value is hidden from you by
`visible:` counts in `meta.total` but in no group, and `meta.groups_partial`
is true.

```text
GET /api/v1/_search?q=type:ticket&limit=1&group_by=status
```

## Grouped list reads (`group_by`)

`GET /api/v1/{plural}?group_by=status,priority&per_group=30` reads a board in
one request. `meta.groups` holds one entry per group in group order: its
`key`, its `total`, and the `ids` of its first `per_group` rows (default 25,
at most 100), which `data` holds in the same order. Totals count only rows
you may read, and a group key must be visible to you on every row.

Two options serve a kanban board as the web app draws it:

- `summary=count,sum:amount` adds one entry per summary to each group's
  `summaries`, in the order asked: `function`, `property` and `value`. The
  functions and property types are those of a board's `column_summary:`. A
  summary covers every row of the group, not only the listed ones. A value
  hidden from you by `visible:` is left out, and that summary says
  `partial: true`.
- `group_by=<relation>` groups by a single-valued outgoing relation
  (`max_outgoing: 1`), as a `columns_from` board does. The key is the id of
  the target a row links to. A row whose target you cannot read has a null
  key, as a row without a link has. A relation key cannot be combined with
  other keys.

At most 8 summaries, each named once. `count` comes from the group totals and
costs nothing extra when the store can answer the grouped read. Any other
summary, and a relation key, read every row of the list, so they cost more
than a plain grouped read, and a list of more than 20,000 rows answers
`422 group_too_large`: narrow it with a filter.

## Reading a past instant (`as_of`)

A read can name an instant with `?as_of=`, an RFC 3339 timestamp with an
explicit zone. The response shows the data as it stood then, gated by
today's ACL. It combines with `world`. Only the PostgreSQL and SQLite
backends support it.

```text
GET /api/v1/controls?world=published&as_of=2025-12-31T23:59:59Z
```

Lists, entity detail and its relations, views, dashboard cards, search,
gantt charts and documents accept it. The caller needs the `history:read`
permission. Under `as_of` every `_actions` verb is
`false`, and `_schema` reports `capabilities.as_of`.

| Status | Code | Meaning |
| --- | --- | --- |
| 400 | `as_of_invalid` | Not an RFC 3339 timestamp with a zone. |
| 400 | `as_of_duplicated` | `as_of` given more than once. |
| 403 | `as_of_forbidden` | The caller lacks the `history:read` permission. |
| 422 | `as_of_read_only` | The request writes. |
| 422 | `as_of_unsupported` | This endpoint cannot read a past state. |
| 501 | `as_of_backend_unsupported` | The backend keeps no version history. |

The guide `docs/point-in-time-reads.md` covers the behaviour in full.

## Command jobs (`_jobs`)

A command can run as a job, which outlives the request that started it:

| Endpoint | Description |
|---|---|
| `POST /api/v1/_jobs?command={id}` | Start the command, with `entity_id`, `list_id` or `view_id` as the stream route takes them (201, the job). |
| `GET /api/v1/_jobs/{job}[?after=N]` | The run so far: its last 1,000 output lines, `dropped`, `next`, `done`, `success`, `error` and `files`. With `after`, only the lines after line `N`. |
| `POST /api/v1/_jobs/{job}/_cancel` | Interrupt the run (204). |

A job is yours alone: anyone else gets the same 404 as for an unknown job.
It runs at most 30 minutes and ends when the server stops. A job lives in
the server process that started it; on another process its id answers 404.
At most 4 jobs run per caller and 32 in all (429 `too_many_jobs` above
that), and a finished job stays readable for 15 minutes, while you keep at
most 8 jobs (64 in all; the oldest finished goes first). Output lines are
cut at 4 KiB and then end in `[line cut]`. `error` holds at most the last
64 KiB of stderr; a longer text starts with `[earlier output cut]`. A run
lists at most 50 files. `/api/v1/_jobs/{job}` is a live path: its output
wakes your subscription to it.

## Analysis (`_analyze`)

`GET /api/v1/_analyze` runs the validation checks over every entity you may
read. A run is kept per reader and per state of the project, so a repeated
read is fast, and requests from one reader that arrive at once share one
run. A change is reflected once the server has seen it, and at the latest
after one minute; a config reload or a restart with a new ACL policy starts
a new run. A read of a past
instant (`as_of`) always runs. A run is never shared between readers,
because its issues show only what that reader may read.

## Documents as Markdown

`GET /api/v1/_documents/{name}` and `GET /api/v1/_documents/{name}/{id}`
answer the rendered HTML in `html`. With `format=markdown`, `markdown` is set
and `html` is empty: the Markdown the renderer composed, before it
became HTML. Its links are as the renderer wrote them; `return_to` applies to
HTML only. Any other `format` is a `400 invalid_format`. Neither form is
sanitized: the Markdown may hold raw HTML, so sanitize what you render.

## Relation context on collection reads

A relation picker can ask `GET /api/v1/_search` or `GET /api/v1/{plural}`
whether each row may be the source of the edge it is about to create. Pass
both parameters:

| Parameter | Meaning |
|---|---|
| `relation` | The canonical name of a declared relation type. An inverse name or an undeclared type is a `400 invalid_relation`. |
| `direction` | Must be `incoming`: each row is a candidate source and the edited entity is the target. Any other value, or a missing one, is a `400 invalid_direction`. |

With both present, every served row carries `linkable`. It is `true` when the caller
may create the `relation` edge from that row's face. Without them, rows carry
no `linkable`.

```text
GET /api/v1/_search?q=type:policy&world=draft&relation=implements&direction=incoming
GET /api/v1/policies?world=draft&per_page=100&relation=implements&direction=incoming
```

On a list, only the served page is judged. The answer costs a fixed number of
extra store reads per request, not per row.

The server computes `linkable` with the checks the write runs: the relation
affordance (`_relations[rel].creatable`) on the source row, and the ACL
request that `CreateRelation` authorizes. For a `scope: content` relation the
edge belongs to the row's face. For an identity relation from a faced type,
the ACL must allow it on every face the type declares, and the affordance is
judged on each face of the source the caller can read. A face hidden from the
caller never changes the answer. The target is not a parameter,
because neither check reads it. This is why `linkable` can differ from the
row's `_actions.update`: a relation create needs the source type's `create`
grant (or a `relation_grants` create permission plus update on the face), and
roles conferred on the entity itself do not count.

`linkable` is a hint, like `_actions`; the write re-authorizes. Outgoing
edges are not supported: their source is the edited entity, so the answer
would be the same on every row.

## Moving an edge (`position`)

On a relation whose outgoing side is
[orderable](../schema.md#ordered-relations-orderable), the single-edge
route moves an edge among its source's other edges of that relation:

```text
PATCH /api/v1/projects/PRJ-1/relations/contains/TASK-7
{"position": {"before": "TASK-2"}}
```

On a relation whose incoming side is orderable, add `"direction": "incoming"`.
The path entity is then the target, and the edge moves among every edge into
it. The last path segment and `before` or `after` name a source by its
address:

```text
PATCH /api/v1/tasks/TASK-7/relations/contains/PRJ-3
{"direction": "incoming", "position": {"after": "PRJ-1"}}
```

A source with faces can link to the target once per face. A bare id names the
source's first place in the order, and `id@face` names the edge from that
face.

`position` names exactly one of these fields:

| Field    | Moves the edge                                          |
| -------- | ------------------------------------------------------- |
| `before` | directly above the edge to this target or source        |
| `after`  | directly below the edge to this target or source        |
| `step`   | one place up (`-1`) or down (`1`) in the complete order |

The server computes the stored order value. `step` exists for a client that
shows one page of the order: moving the last row of a page down needs the
first row of the next page, which that client does not have.

A move considers only the edges the caller can see, on the source's face in
the address. A `step` skips edges to entities the caller cannot read, and the
new value comes from visible neighbors only. When no value fits between them,
the server renumbers the visible edges to 1, 2, 3 and so on. Edges the caller
cannot see keep their values, so their place among the renumbered edges can
change. This way a move neither reveals nor rewrites an edge the caller cannot
see. On a content-scoped relation, address the source with its face, as in
`POL-1@draft`; the response's `relation_order.anchor` already does.

On the incoming side, a renumber writes the edges of other sources. The
caller must therefore be allowed to update the edge from every source it can
see, and `_order_in` must be writable on each. Otherwise the move answers
`403` and writes nothing.

| Answer | When |
| --- | --- |
| `204` | The edge moved. |
| `400 order_position_invalid` | `position` names no field or several, or is sent together with `meta`. |
| `400 relation_not_orderable` | The relation is not orderable on the side the request names. |
| `403` | The caller may not write an edge the move may write, or the order property is read-only for them. |
| `404` | The `before` or `after` target is not a sibling, or the caller cannot read it. Both give the same answer, so the route does not reveal whether an entity exists. |
| `500 internal_error` | The store failed. The server logs the cause; the answer does not include it. |

### Reading the order

A list read scoped to an entity page tab (`scope_page`, `scope_tab`,
`anchor`) whose relation is orderable on the tab's side returns its rows in
the anchor's edge order when the request has no `sort`. The response then
carries `meta.relation_order`:

```json
"relation_order": {"relation": "contains", "anchor": "PRJ-1", "anchor_type": "project", "movable": true}
```

On an incoming tab the object also has `"direction": "incoming"`. It may have
`addresses`, which maps a row id to the address a move names that row by,
such as `"POL-1": "POL-1@published"`. A row not in the map is named by its id.

`movable` is `true` when the caller may move the anchor's edges with the
route above. A request with `sort` gets that sort and no `relation_order`. A
detail view section in relation order carries the same object as
`relationOrder`. Neither appears when the caller cannot read the order
property; on the incoming side, that is checked for every source.

## Relations field

Each value of the `relations` map is one of TWO shapes:

### Modern (JSON:API §9-shaped)

```json
{"tagged": {"data": [{"type": "label", "id": "L-001", "meta": {"weight": 5}}]}}
```

A wrapper is either a **replace** (`data`) or a **delta** (`add` and/or
`remove`). Sending `data` beside `add` or `remove` returns 400
`wrapper_invalid`.

Three cases for `data`:

1. **Relation type absent from the map** → leave all edges of that type alone.
2. **`data: []`** → remove all edges of that type from this entity that the
   caller can read.
3. **`data: [{type, id, ...}, ...]`** → the array IS the new desired set. Edges
   in the list are kept (or upserted with new meta/content); edges the caller
   can read that are absent from the list are removed.

A replace never touches an edge the caller cannot read. An incoming edge whose
source face is hidden from the caller is left alone, so a client cannot delete
what it was never shown.

An upsert that names an entity the caller cannot read, at either end of the
edge, returns 422 `target_not_found`, exactly as for an id that does not exist.
So does an incoming `ID@face` whose face the caller cannot read. Nothing is
written.

### Delta: `add` and `remove`

```json
{"tagged": {"add": [{"type": "label", "id": "L-003"}], "remove": [{"id": "L-001"}]}}
```

- `add` upserts each listed edge: it creates a missing edge and merges
  `meta`/`content` into an existing one.
- `remove` deletes each listed edge. Removing an edge that does not exist is a
  no-op, so a retried request succeeds. `type` is optional on a removal.
- Every edge not listed is left alone.
- Naming one edge in both `add` and `remove` returns 400 `shape_conflict`.

The data-entry SPA sends deltas only. A replace computed from what one user can
see is a delete of whatever changed since, and a delta is not.

### Incoming edges and faces

An incoming edge of a content-scoped relation type (`scope: content`) belongs
to one face of its source. `POL-1@draft` and `POL-1@published` citing this
entity are two edges. In an incoming wrapper (an inverse key), `id` may name
the source face as `ID@face`:

- `ID@face` names that face's edge.
- A bare `ID` names the edges that source already has to this entity. `data`
  and `add` keep all of them. `remove` needs exactly one, and otherwise returns
  422 `face_required`.
- A bare `ID` with no edge yet resolves as a single create does: the source's
  one writable face, or 422 `face_required` when there are several.

`GET /api/v1/{plural}/{id}/relations` and `.../relations/{rel}?direction=incoming`
list the incoming edges whose source face the caller can read. The ACL decides
this; the world does not. Each such row of a content-scoped type carries:

| Field | Meaning |
|---|---|
| `face` | The source face the edge belongs to. Address the edge as `ID@face`. |
| `editable` | `false` when the caller may not remove the edge. A hint; the write re-authorizes. |

The single-edge routes (`PATCH`/`DELETE .../relations/{rel}/{target}?direction=incoming`)
accept `ID@face` as the target. A bare target that matches edges from several
faces returns 422 `face_required`; one that matches no edge the caller can read
returns 404 `relation_not_found`.

### ⚠️ Data-loss footgun

**Sending `data: []` deletes every edge of that relation type from this
entity.** This is the most dangerous shape in the wire format. If your client
builds the PATCH body via object spread on a not-yet-fetched form state —
`{relations: {tagged: {data: []}}}` is the default empty form value — the
first auto-save fire silently wipes the entity's tagged edges.

**Mitigations:**

- **Fetch before edit.** A client that auto-saves must complete its initial
  GET before issuing the first PATCH that touches `relations`.
- **Omit unsubmitted relations.** If the user hasn't touched the relation
  type, don't send it. Absent → leave alone is the safe default.
- **Prefer a delta.** `add`/`remove` cannot delete an edge it does not name.
- **`data` field is required when the wrapper appears.** `{"tagged": {}}`
  returns 400, not a silent empty array. This catches the most common
  malformed-request case where a client constructed the wrapper but forgot
  to populate `data`.

### Per-edge fields

Each entry in `data` or `add` is a resource identifier with these fields:

| Field | Required? | Semantics |
|---|---|---|
| `type` | yes | Target entity type. **Soft check**: a mismatch surfaces a `target_type_mismatch` warning and writes the edge anyway. |
| `id` | yes | Target entity ID. A target that does not exist, or that the caller cannot read, returns 422 `target_not_found` before anything is written. |
| `meta` | optional | Per-edge properties. **Upsert** — keys merge into existing meta. **Soft check**: unknown keys against the relation's closed schema produce `unknown_meta_key` warnings, but persist. |
| `meta_unset` | optional | Keys to clear after the merge. Mirrors `properties_unset` at the entity level. Non-string elements → 400 at unmarshal. |
| `content` | optional | Per-edge markdown body. **Upsert** — present (including empty string) replaces, absent leaves alone. **Hard 422**: present on a relation type without `content: true` (the file format can't hold a body). |

### Legacy (IDs-only)

```json
{"tagged": ["L-001", "L-002"]}
```

The legacy shape continues to work. Set semantics: edges in the list are kept
or created (with empty meta and empty content); edges absent from the list
are removed.

Mixing the two shapes in one PATCH body returns 400 with a stable
`shape_mixed` error code.

## Server errors

A 500 means the server failed, not the request. The server logs the cause,
and the response does not include it, because a store or database error can
name data the caller may not read.

- On `/api/v1` endpoints, `code` and `title` say which operation failed and
  `detail` ends in `check server logs`. A `relation_write_failed` detail also
  names the relation, op and target, which all come from the request.
- The settings and theme endpoints answer `{"error": "<what failed>; check
  server logs"}`.

## Validation policy

Validation findings split into three classes. Relation endpoint-type checks
belong to the 422 class, not the warnings class.

### Hard 400 — request shape errors

Detectable without consulting the schema.

- Malformed JSON in body
- Relation wrapper missing required `data` field (`{"tagged": {}}`)
- Resource identifier missing `type` or `id`
- Mixed legacy + modern shapes in one body (`shape_mixed`)
- Non-string element in `meta_unset` array (`meta_unset_invalid`)
- `data` field has unexpected type (string, scalar, etc.)
- `data: null` on a wrapper (treated same as missing)
- Unknown sibling key in modern wrapper (only `data`, `add` and `remove` allowed)
- `data` beside `add` or `remove` (`wrapper_invalid`)
- One edge in both `add` and `remove` (`shape_conflict`)

### Hard 422 — structural impossibilities

The storage layer literally cannot persist this state.

- Unknown relation type (`unknown_relation_type`) — no defined storage location
- Writing `content` on a relation type without `content: true` (`content_not_supported`) — the file format has no body slot
- A bare source id that names several faces' incoming edges where one edge is needed (`face_required`)
- An `owning:` relation edge that would give an entity a second owner, own an
  entity that owns others, or make an entity own itself (`owning_rule`). A
  hand editor can produce these states, so this is the one 422 that is not a
  storage impossibility. It is a 422 because the delete cascade and the
  owner's page both assume one owner and one level; `rela analyze owning`
  reports data that breaks the rules anyway.
- An edge whose source type is not in the relation's `from` list
  (`source_type_not_allowed`) or whose target type is not in its `to` list
  (`target_type_not_allowed`). A relation's endpoint types are a hard
  contract on every write surface, so this is not a storage
  impossibility either. The code names the end of the canonical edge whose
  type is wrong, whether the request used the canonical or the inverse
  name: a peer sent under an inverse name is the edge's source. The path
  entity's own type is checked only for a wrapper that adds or keeps an
  edge; `data: []` or a `remove` creates nothing and is not refused. An
  existing edge of a disallowed type that `data` or `add` names again is
  refused too, so it cannot be kept or have its meta changed. A peer the
  caller cannot read is reported as missing (`target_not_found`), never by
  its type. The per-edge `POST /api/v1/{plural}/{id}/relations/{rel}`
  returns the same codes.
- Content or relation content that holds a complete git conflict block at
  the start of a line, also inside a code fence (`conflict_block`). The file
  store would read it back as an unresolved merge, so it refuses the write.
  Indent the marker lines of an example. The detail never repeats the
  content. In the relation-apply phase of a PATCH the title adds that the
  entity may already have been saved.
- A property or relation-meta value that holds a NUL character
  (`validation_failed`). No store can hold one. The detail names the property
  and never the value. In the relation-apply phase the title adds that the
  entity may already have been saved.

### 200 + warnings — soft conditions surfaced inline

Everything else previous drafts would 422 on. The API performs the requested
write and returns warnings in the response body so UIs surface them
non-blockingly. Each warning is `{code, path, detail}` where:

- `code` is stable and matches the corresponding `analyze` finding code
- `path` is an RFC 6901 JSON Pointer to the offending field
- `detail` is a human-readable explanation

Warning codes:

**Entity-level** (soft conditions on the entity itself):

| Code | When |
|---|---|
| `required_property_unset` | Required entity property is missing or empty after the write |
| `property_type_mismatch` | Entity property value has the wrong primitive type (e.g. integer expected, string supplied) |
| `property_value_invalid` | Entity property value is the right type but outside the declared constraint (enum value not allowlisted, malformed date, bad RRULE, regex mismatch) |

**Relation-level** (soft conditions on a relation edge):

| Code | When |
|---|---|
| `target_type_mismatch` | Target's actual type doesn't match `data[i].type` |
| `unknown_meta_key` | Meta key not declared in the relation's closed schema |
| `required_meta_unset` | Required meta property absent after merge |
| `meta_type_mismatch` | Meta value's type doesn't match the declared property type |

The `orphans` and `validations` analyze checks surface the same
findings; clients may de-duplicate by `code`.

Entity-level warnings reflect the **post-write entity state** — if the
saved entity has a missing required field even after this PATCH (because
the field was already missing on disk), the warning surfaces on every
write. This is by design: API contract is "what's wrong with this entity
right now," not "what this PATCH broke." UI surfaces (auto-save, etc.)
are responsible for warning-fatigue mitigation if that becomes a UX
problem.

## Atomicity

The handler runs in three phases:

1. **Validate** — relation validation runs FIRST. On 400/422, no writes occur.
2. **Update entity** — only if the request actually changed `properties` or `content`.
3. **Apply relations** — adds/updates/deletes per the diff, through the
   entity manager.

The validation-first ordering means a relation 422 leaves the entity
**untouched**. The unavoidable atomicity gap is mid-write-loop store failures
(disk full, permission denied, etc.) — these are rare, irrecoverable, and
return a 500 with `relation_write_failed` (a conflict-block refusal answers
422 `conflict_block` instead, and a NUL in the meta 422 `validation_failed`). The legacy reconciler had the same
property; this PR doesn't make it worse. Concurrent requests that add or drop
the same edge are not failures: the reconciler switches between update and
create when it finds the edge in the other state, and answers 409 `conflict`
only if the edge keeps flipping under it.

A PATCH does not use a store transaction, so this gap holds on every
backend. For a local-first tool with single-writer-typical workloads, the
documented gap is acceptable. To create several entities and their relations
all or nothing, use [`POST /api/v1/_batch`](#batch-create-_batch) on a
backend that rolls back.

## No-op suppression

The diff classifier compares each desired edge against the current graph
state. If the post-merge `(properties, content)` byte-equals the current
state, no write occurs and no SSE event fires. Auto-save's primary path
(re-saving an unchanged form) writes zero relation files and broadcasts
zero events.

Comparison uses `reflect.DeepEqual` after merging meta + applying meta_unset.
Both sides come from the same Go-native unmarshal path (JSON or YAML), so
type coercion (`int(5)` vs `float64(5)`) hasn't been an issue in practice. If
it surfaces, the fallback is a `valueEqual` helper in `internal/model`.

## Automation interaction

When `properties` or `content` changes trigger an `entity:updated` automation,
the automation runs during Phase 2. Phase 3 (relation reconcile) computes its
diff against the pre-automation graph state — **automation-created relations
that conflict with the desired set may be deleted and recreated**. This is
the same hazard the legacy reconciler has today.

## Owned items (`_owner`)

An entity reached through an `owning:` relation (see "Owned Items" in
`docs/schema.md`) carries `_owner` on list rows, search hits and the
`_views` entry:

```json
"_owner": { "id": "TASK-1", "type": "task", "title": "Plan launch", "relation": "subtask" }
```

Rows of a `display: related` view section carry it too. A client links the
entity to `/entity/<owner type>/<owner id>#<entity id>` instead of to its own
page.

`_owner` is present only when the principal can read exactly one owner, and
that owner has no readable owner of its own. An owner the principal cannot
read is never named, and an entity with irregular ownership has no `_owner`.
The `title` is the owner's display title as this principal may read it.

## SSE events

`GET /api/v1/_events` is a stream of staleness signals, not an event log. A
write produces at most one `entity:changed` frame per entity type, with data
`{"type": "<type>"}` and no entity id. The frame arrives after the write is
stored, whichever process made it. A connection only receives types its
principal may read. Writes that change nothing, and writes rejected with
400, 403 or 422, produce no frame. Relation writes produce no
`entity:changed` frame of their own. For changes that a per-type signal
misses, such as a related entity or an access change, use
[live views](#live-views).

Frames:

| Event            | Data                         | `id:` | Meaning                                              |
| ---------------- | ---------------------------- | ----- | ---------------------------------------------------- |
| `ready`          | `{"conn": "<id>"}`           | yes   | First frame; the stream starts at this position      |
| `refresh`        | `{"reason":"resync", "conn": "<id>"}` | yes | First frame instead of `ready`: re-fetch everything |
| `entity:changed` | `{"type": "<type>"}`         | last  | Entities of the type changed; re-fetch them          |
| `live:changed`   | `{"key": "<key>"}`           | no    | A subscribed GET's response changed; re-fetch it     |
| `ping`           | `{}`                         | yes   | Sent every 25 seconds                                |
| `refresh`        | `refresh`                    | no    | Files changed; re-fetch everything                   |
| `config-error`   | `{"file": ..., "error": ...}` | no   | An `app.yaml` reload was rejected              |
| `config-changed` | `config-changed`             | no    | A Configure save replaced the server; reload the page |
| `git`, `git:status` | `git`, `{}`               | no    | Git status changed                                   |

`conn` names the stream for [live views](#live-views). The legacy
`GET /api/events` stream sends `ready` with `{}` and no live views.

Changes within 200 ms are coalesced. In a burst, only the last
`entity:changed` frame carries an `id:`.

**Resuming.** The `id:` is an opaque resume token. To reconnect without
missing changes, send the last token you received in the `Last-Event-ID`
header or the `last_event_id` query parameter (the header wins when both are
present). The server then sends one `entity:changed` frame for every readable
type that changed since that token, however long the client was away. A
token the server cannot use (malformed, from another server process, or from
before a restart) yields a first frame of `refresh` with
`{"reason":"resync"}`; the client must then re-fetch everything it shows.
Tokens are encrypted, carry no authority, and do not reveal how many changes
happened between them.

Resume covers every change the server received from its store. Under extreme
write bursts the store can drop change notifications; a change lost that way
is missed by live streams and by resume alike.

### Live views

A client can ask the stream to tell it when a specific GET response changes
for it. After each change, the server repeats every subscribed
GET as the subscribing user, through the same handlers and access checks as a
real request, and compares a hash of the status and body with the previous
one. When the hash moves, the stream sends `live:changed` with the client's
own key. The frame carries nothing else; the client re-fetches the GET.

This covers what `entity:changed` cannot: a view that shows related entities,
a list column from another type, and gaining or losing access. A GET that
starts returning 404 is a change.

Set a stream's subscriptions with:

```http
PUT /api/v1/_events/{conn}/subscriptions
Content-Type: application/json

{"subscriptions": [
  {"key": "detail", "path": "/api/v1/tickets/TKT-1"},
  {"key": "list", "path": "/api/v1/tickets?per_page=25&filter[status]=open"},
  {"key": "view", "path": "/api/v1/_views/ticket/TKT-1?world=published"}
]}
```

The body replaces the whole set; an empty list clears it. The answer is 204.

- `key` is the client's label: 1 to 64 characters of letters, digits and
  `_ : . -`, unique within the request.
- `path` is one of these GETs: an entity
  (`/api/v1/{plural}/{id}`, query `include`, `fields`, `world`), a list
  (`/api/v1/{plural}`, the list query parameters including `filter[...]`),
  a view (`/api/v1/_views/{type}/{id}`, query `world`), an entity's
  presence (`/api/v1/{plural}/{id}/_presence`, query `world`), the inbox
  (`/api/v1/_inbox`, query `limit` and `kinds`) or the inbox summary
  (`/api/v1/_inbox/summary`, no query; it answers the inbox's counts for a
  badge). Each waiting entry of the inbox carries its waiting `message`,
  `session.cause`, `session.transitions`, `actions` and `last_seq`; the
  summary carries none of them. The realtime guide describes the fields.
  A gantt (`/api/v1/_gantts/{name}`, query `root`, `q`, `filter[...]` and
  `world`, each at most once) is also accepted. A stream holds at most 2
  gantt subscriptions and an identity at most 4 (all anonymous callers
  together count as one identity), because a gantt replay
  loads every row of its types. An unknown gantt name replays to the
  route's 404. These read routes are accepted too, with the query keys
  their GET takes: the sidebar badges and generated entries
  (`/api/v1/_nav_status`, `/api/v1/_nav_items`, query `space`), your
  account (`/api/v1/_me`), flows (`/api/v1/_flows`, `/_flows/tasks`,
  `/_flows/runs`, `/_flows/runs/{id}`), a dashboard and its cards
  (`/api/v1/_dashboard`, `/_dashboard/card`), search (`/api/v1/_search`), a
  sankey (`/api/v1/_sankeys/{name}`) and a document
  (`/api/v1/_documents/{name}[/{id}]`, no `refresh`). The sidebar badges,
  dashboards, cards, sankeys, documents and a search with `group_by` count
  against the gantt limits above, because their replays may read every row
  of a type. A write to the entity graph, a lease change or a reload
  replays them. A `command:` document over an entity is served from its
  render cache, so it may frame only when that entity changes. Records
  (`/api/v1/_records/{type}`, `/_aggregate`, `/_batch`, `/_transaction`),
  comments (`/api/v1/_comments/{type}/{id}`), your piles (`/api/v1/_piles`,
  `/_piles/{id}`) and git status (`/api/v1/_git/status`) are live too: a
  successful write to that record type, that entity's comments or your
  piles, or a git sync, replays only those subscriptions. A write on
  another server process reaches them within about 15 seconds. A records
  aggregate without `owner` counts against the gantt limits. Any other path or query parameter
  is a 400, and so is a presence path with a bare id on a type that has
  faces. Subscribing to a presence path is what makes you a viewer; see
  [Presence](#presence-_presence). The channel paths are in the realtime
  guide.
- An inbox path takes each key at most once, and no `cursor`: only the
  first page is live. A bad `limit` or `kinds` value is a 400, as on the
  GET. Equal requests are one subscription: the server sorts `kinds` and
  drops repeats, and writes `limit` without leading zeros. Inbox
  subscriptions are checked at most every 2 seconds (4 seconds with the
  file channel store), and every 14 seconds (12) whether or not anything
  changed; the realtime guide says what wakes
  them.
- A list path cannot carry the free-text `q`: its hits are gated after a
  capped search over every entity, so a hidden write could change the visible
  result and a frame would signal that write.
- A stream holds at most 16 subscriptions (400 above that), and one user at
  most 64 across all their streams (429). Unauthenticated callers all share
  one identity, so for them only the per-stream limit applies.
- The PUT reads each new subscription once, as the baseline, before it
  answers 204. Re-fetch once after the 204: that response is at least as new
  as the baseline, so any later change is reported. If the baseline read does
  not finish in time, a later check takes it and sends a frame.
- `{conn}` is the id from `ready`. An unknown id, a closed stream and another
  user's stream all give 404: wait for the next `ready`. A stream opened with
  different credentials (for example, other roles) gives 409
  `stream_principal_stale`: reconnect the stream.

Checks run in rounds on a fixed 500 ms clock, when anything changed since the
last round. Each distinct (user, path) pair is checked once per round however
many streams subscribe to it. A round checks at most 256 pairs and starts no
check after 10 seconds. The pairs it skips get a `live:changed` frame without
a check, so the client re-fetches. The next round starts where the last one
stopped, so every pair is checked in turn. A skipped pair is also checked on
the next tick, even when nothing else changed. There are three
exceptions, which get no frame when a round skips them and are checked on
a later tick instead:

- An inbox path never gets a frame without a check, in any round.
- A list with `busy` gets none in a round that is not a full re-check: a
  round started by channel changes, presence changes, the periodic safety
  check or the retry of skipped pairs. In a full re-check (after an entity
  change, a lease change or a reload) it gets the frame like any list.
- A pair that a round that is not a full re-check checks only because an
  earlier round skipped it gets none. It already had its frame when it was
  first skipped.
- A list in delta mode gets none. It is checked on the next tick.

### Delta mode for lists

A list subscription can carry `"mode": "delta"`. The stream then sends the
rows themselves, so the client keeps the list without re-fetching it. The
default mode is `"notify"`. Delta mode on any other path is a 400
`invalid_mode`.

```json
{"subscriptions": [
  {"key": "todo", "path": "/api/v1/tickets?filter[status]=todo", "mode": "delta"}
]}
```

A delta subscription gets `live:delta` frames:

```text
event: live:delta
data: {"key":"todo","reset":true,"status":200,"rows":[{...},{...}],"order":["/api/v1/tickets/TKT-1","/api/v1/tickets/TKT-2"],"head":{"meta":{...}}}

event: live:delta
data: {"key":"todo","rows":[{...}],"remove":["/api/v1/tickets/TKT-1"],"order":["/api/v1/tickets/TKT-2","/api/v1/tickets/TKT-3"]}
```

- A row is named by its `_self` address, which carries the face on a type
  with faces, or by its `id` when the row has no `_self`.
- `reset: true` means: replace every row with `rows`, in `order`. The first
  frame after the PUT is a reset. A later PUT that keeps the same key, path
  and mode keeps the subscription and sends no reset; to get a fresh reset,
  use a new key. `status` is the list's status on a reset. A reset of an
  empty page, or with a status other than 200, has no `rows` and no
  `order`.
- Without `reset`, `rows` holds the rows that are new or changed, `remove`
  the rows the stream sent before that left the list, `order` all row
  addresses in order when the order changed, and `head` the response
  without `data` (`meta`, `_actions`, `included`) when it changed. The keys
  of `head` may be in another order than in the GET.
- Several changes before the client reads the stream arrive as one frame.
- A list whose response is larger than 1 MiB, or whose rows cannot be told
  apart, gets `live:changed` instead: re-fetch it. The next list the server
  can compare arrives as a reset.
- A grouped list (`group_by`, `per_group`) works in both modes. `order`
  runs through the groups in group order, and `head.meta.groups` holds each
  group's key, total and first ids whenever a total or a group's ids
  change. Split `order` into groups by the length of each group's `ids`:
  the ids are bare entity ids, while `order` names rows by `_self`. With
  `per_group=0` the frames carry only the head. A large board can pass the
  1 MiB limit; ask for fewer `fields` or a smaller
  `per_group` to keep delta frames. `cursor` with `group_by` is a 400, and
  so is `summary`: a live grouped list carries no summaries.

A frame carries only what the GET of that path returns to you. `remove`
names only rows this stream sent you, so an entity you cannot read never
appears in a frame.

A change can land while a PUT takes its baseline. The round skips that
subscription, and checks it on the first tick after the PUT stored the
baseline. A frame then comes only if the response differs from the
baseline.

When only presence changed, the round checks only the presence subscriptions
on the faces whose viewers changed, on the same clock. It has the same limits
and its own rotation. When nothing else changed, the skipped pairs and the
subscriptions whose baseline missed a change are checked in this round.

## Presence (`_presence`)

Presence lists who else has an entity open.

```http
GET /api/v1/{plural}/{id}/_presence
```

```json
{"viewers": [{"user": "bob@example.com", "tool": "data-entry", "since": "2026-10-12T10:00:00Z"}], "more": 3}
```

- `viewers` lists at most 20 viewers, oldest `since` first, then by `user`.
  `more` counts the viewers past those 20 and is always present.
- `since` is RFC 3339 UTC in whole seconds: when the viewer opened the entity.
- Several tabs of one user and tool are one viewer. You are never listed, from
  any tool.
- Presence is per face. `{id}` is an address that resolves as a write's
  does: on a type with faces it must name one (`ID@face`), and a bare id is a
  422 `face_required` listing the faces you can read. On a type without
  faces, use the bare id. Viewers of another face are not listed.
- A hidden, absent or wrong-plural entity, a malformed address, and an entity
  hidden in the `world` you name all get the entity GET's 404. The 422 comes
  only for an entity you can read. A method other than GET is a 405. The
  response is not cached (`no-store`).

**Joining.** This GET never adds you. You become a viewer by subscribing to
the same path on the live event stream (see [Live views](#live-views)), while
the server's check of that subscription answers 200:

- You join on the PUT's baseline read. Other subscribers get `live:changed`
  within two ticks of the 500 ms clock, and a `GET` lists you from the next
  tick on.
- Closing the stream or dropping the subscription keeps you listed for 15
  seconds. Subscribing again within that time keeps your `since`.
- A check that answers 404, for example after you lost read access, removes
  you at once. A check that does not finish in time also removes you at once,
  and the next successful check adds you back with a new `since`.
- A check that a round skips under load changes nothing: you stay listed
  with your `since`. The skipped check runs in a presence round on the next
  tick, without waiting for another change. Each round checks at most 256
  pairs, so with no other change n skipped pairs are all checked within
  ceil(n/256) ticks; revocation takes effect then, and a `GET` reflects it
  one tick later. A check that comes back unchanged sends nothing.
- Unauthenticated callers are never listed.
- A user is listed on at most 64 entities at a time, the 15-second tail
  included, and a server lists at most 4096 viewers in all. Past either limit
  you are not listed, and each change in that face's viewers tries again.
- A subscription that is not listed, because it is unauthenticated or over a
  limit, still gets `live:changed` when the viewers of its face change.

Presence lives in the memory of one server process. A restart or a
configuration reload clears it, and clients reconnect and join again.

## ETag / If-Match

The handler honors `If-Match: <etag>` for optimistic concurrency control.
The ETag is computed against the entity's current `properties + content`
and its outgoing edges. Mismatch → 412 Precondition Failed. It does not
cover `_lease`; see [Leases](#leases-_lease-_leases) for why the GET never
answers 304 when the server has leases.

The ETag covers only what the caller may see. Properties hidden from the
caller by a `visible:` grant are left out of the hash. So a GET, the
`If-Match` check and the PATCH response give one caller the same ETag for
the same row, and a change to a hidden value does not change it. Hashing
hidden values would let a caller test guesses for them offline.

The precondition is re-checked by the store, atomically with the write. So
two `rela-server` processes against one PostgreSQL database cannot both pass
the compare and overwrite each other. A write that loses that race
now returns 412 as well — the same status, and the same remedy for the client:
re-read, re-apply, retry.

### A single relation

`GET /api/v1/{plural}/{id}/relations/{rel}/{target}` answers with the
relation's `meta`, `content` and `_redacted`, and an `ETag` over the
relation as the caller sees it, hidden meta removed. `PATCH` on the same
path honors `If-Match` with that ETag: a mismatch is 412
`precondition_failed`. The store compares the version again inside the
write, so an edit that lands between the check and the write is a 412 too.
The PATCH response is redacted like the GET and carries the new `ETag`.
Without `If-Match` the update is unconditional.

`POST /api/v1/{plural}/{id}/relations/{rel}` answers 201 with the new
edge (`from`, `type`, `to`, and `meta` as the caller sees it). A create
also answers the edge's `ETag`, the same one a GET of the edge from its
source serves, which the relation PATCH and DELETE take as `If-Match`.
Meta keys the relation does not declare, or values of the wrong type, are
stored and reported in `warnings` with `code` and a `path` of
`/meta/<key>`. `relations_version` is the path entity's
`_versions.relations` after the write, for a following entity PATCH's
`preconditions.relations`. It covers the entity's outgoing edges, so an
incoming create leaves it unchanged. It is absent if it could not be read.

### DELETE

`DELETE` on an entity or on a single relation honors `If-Match` too, with
the ETag of the GET on the same path. A mismatch is 412
`precondition_failed`, and nothing is deleted. Remote sync uses this so it
deletes only a row it has compared. Without `If-Match` the delete is
unconditional. The delete checks the stored row again in the same
transaction that deletes it, so a write that lands after the compare is a
412 too. That check covers every field, including fields hidden from the
caller, so such a write can turn a matching `If-Match` into a 412.

## Last-updated time (`_updated`)

A per-entity GET, the entity in a write response, a view entry and a single
relation GET carry `_updated`: the time the row last changed, in RFC 3339
UTC. It is served only when nothing on the row is hidden from the caller.
When a field is in `_redacted` or otherwise withheld, `_updated` is left
out, because a change to the hidden field moves it too. A relation GET
also leaves it out when the caller's `visible:` list for the relation type
could hide a meta key the edge does not carry now. List rows and
search results never carry it. Two-way sync uses it for the `latest`
conflict rule (see [Two-way sync](../remote-sync-two-way.md#conflicts)).

On the file-system backend, a row nobody wrote since the server started
has its file's modification time.

## Per-field preconditions (`_versions`, `preconditions`)

The ETag covers the whole entity, so a client that saves one field at a time
would have every save refused after any unrelated edit. Per-field version
tokens let the server refuse only a write whose own field changed.

The single-entity GET, the PATCH response, a view's `entry` and each row of
a list response carry `_versions`: one opaque token per visible field. A
board can send a row's token with a drag, so the move is refused if another
user changed that field after the board was loaded.

```json
"_versions": {
  "properties": {"status": "5f0c2a91", "title": "c3d1e7b0", "effort": "0a4e9d12"},
  "content": "9b77e0c4",
  "relations": "e41f08aa"
}
```

- `properties` has a token for every property on the wire and for every
  declared property that is unset. A redacted property has no token, because
  a token of a hidden value would let a caller test guesses against it.
- `content` covers the body. A list row has a `content` token only when it
  was requested with `include_content=true`.
- `relations` covers the entity's visible outgoing edges as one set, because a
  PATCH replaces relation lists rather than single edges. A view's `entry` and
  a list row have no `relations` token. Incoming edges have no token, so a PATCH that
  replaces an incoming list is not guarded.

Tokens are opaque. Compare them for equality and send them back; do not parse
them.

A PATCH may name, for each field it writes, the token it based the edit on:

```json
{
  "properties": {"status": "done"},
  "preconditions": {"properties": {"status": "5f0c2a91"}}
}
```

- A precondition on a field the PATCH does not write is a 400
  `invalid_precondition`.
- A field without a precondition is unchecked. A PATCH without
  `preconditions` behaves as before.
- When a token differs from the stored value's, the PATCH writes nothing and
  answers 412 with two extension members: `conflicts` (per failed field, the
  `expected` and `actual` token) and `versions` (the current tokens).

```json
{
  "type": "https://rela.dev/errors/precondition_failed",
  "title": "Entity has been modified",
  "status": 412,
  "conflicts": {"properties": {"status": {"expected": "5f0c2a91", "actual": "77aa0e3c"}}},
  "versions": {"properties": {"status": "77aa0e3c", "...": "..."}, "content": "9b77e0c4", "relations": "e41f08aa"}
}
```

`conflicts` can be empty. That means another write landed between the check
and this write without touching the named fields; resend the same request.
The server does not retry on the client's behalf, because only the client
holds the value its edit started from and so only the client can merge.

The property and content checks are atomic with the write on every backend.
The relations check holds only within one `rela-server` process.

The SPA's autosave sends a precondition for every field it writes. On a 412
naming fields, it fetches the entity and merges each field three-way: a
property is written only if the stored value still equals the one the user
started from; a body is merged by line; relation lists are merged as sets. A
field that cannot be merged is reported to the user and not written. For a
body, the editor then shows the other side's text with the user's lines in
each conflicting region, so the user's next edit overwrites only those
regions.

## Check order

The handler runs its checks in a fixed order:

1. Resolve the entity. A hidden or missing entity returns 404.
2. Refuse a locked entity, then parse the body (400 on bad JSON).
3. If the body changes properties or content, ask the entity manager
   whether the caller may update the entity (`Manager.AuthorizeUpdate`). This
   is the manager's own write check, so the 403 and its one `denied-write`
   audit row are the ones the write itself would produce. The write then
   reuses this decision and does not ask again. Nothing else runs
   first: no ETag, no field verdicts, no edge reads.
4. Check `If-Match` (412), then the field and relation verdicts (403), then
   the per-field `preconditions` (400 or 412), then write.

So a caller who may not update the entity gets 403 even when its `If-Match`
is stale. A caller who may write a field but may not update the entity gets
the entity-level 403, not the field one. A body that only changes relations skips step 3. Each edge is
authorized on its own when it is written.

## MCP and Lua content semantics

`entitymanager.RelationOptions.Content` is `*string` — pointer-vs-string
distinguishes "leave alone" from "set to empty". Two callers have notable
boundary semantics:

- **MCP `create_relation` tool**: an empty `content` string on the request
  is treated as "leave alone" (helper `nilIfEmpty` in `internal/mcp/`). To
  clear, omit `content` or pass `null`.
- **Lua `rela.update_relation`**: an explicit empty string clears the body
  (matches the user-intuition that `content = ""` means empty). To leave
  alone, omit the field.

## Action affordances (`_actions`)

Every entity and list response carries an `_actions` map describing
which write verbs the **current principal** can apply to the resource.
The Vue SPA consults this map to render write controls (buttons, menu
items); `false` verbs are hidden, `true` verbs render.

### Per-item shape

```json
{
  "id": "TKT-001",
  "type": "ticket",
  "_actions": {
    "update": true,
    "delete": false,
    "rename": true
  }
}
```

### Per-collection shape

```json
{
  "data": [...],
  "meta": {...},
  "_actions": {
    "create": true
  }
}
```

### Phase 1 verb vocabulary

The closed set of verbs in phase 1, matching `acl.Op` exactly:

| Verb | Scope | `acl.Op` |
|---|---|---|
| `create` | per-collection | `OpCreate` |
| `update` | per-item | `OpUpdate` |
| `delete` | per-item | `OpDelete` |
| `rename` | per-item | `OpRename` |

For a type that declares faces, the collection map also carries one
`create@<face>` key per declared face, and `create` is true when any of
them is. A faced type has no implicit face to create on, so `create` alone
cannot say where a create may land. The SPA's create form reads these keys
to offer a face picker when the form's world declares no `create:` face.

`rename` on a faced entity is true only when the principal holds a `rename:`
grant on its type, the rule the rename itself applies. A rename moves the
whole family, so update grants on the faces do not count, and the answer does
not depend on which faces exist.

`transition:<state>` and `relation:<type>:add/remove` will follow once
the ACL layer learns to represent them (gated on a separate ACL v0.5
work item). Until then the SPA continues to render workflow controls
unconditionally and falls back to the server's 403 on disallowed
transitions.

### Detail-page actions (`action:<id>`)

A per-item `_actions` map may also carry keys of the form `action:<id>`, one
per [action with `available_on`](../data-entry.md#actions-on-the-detail-page)
that the principal may run against this entity at its face. These keys are
only ever `true`. **Absence means "not offered"**, the opposite of the verb
keys, because only the server can list which actions apply.

```json
"_actions": { "update": true, "action:regenerate-soa": true }
```

`POST /api/v1/_action/<id>` with `{"entity_id": "<ID>@<face>"}` checks the same
rules before the script runs:

| Status | Error code | When |
|---|---|---|
| 403 | `permission_required` | The caller lacks the action's `permission:`. Applies to every action, with or without `available_on` |
| 404 | `entity_not_found` | No `entity_id`, or the entity does not exist or the caller may not read it at that face |
| 403 | `action_not_available` | Type, face or `when` does not match |
| 409 | `config_reloaded` | The configuration was reloaded while the request waited; retry |

### List-button actions (`action:<id>` on a list response)

A list response's `_actions` map may carry `action:<id>` keys too: one per
action in the [`toolbar_actions`](../data-entry.md#buttons-on-a-list-toolbar_actions)
of a list over that entity type whose `permission:` the principal holds. Like
the detail-page keys, they are only ever `true`, and absence means "not
offered". The endpoint is keyed by entity type, so the map covers every list
over the type; the SPA renders only the IDs in the list on screen.

```json
"_actions": { "create": true, "action:vvt-nieuw": true }
```

The SPA runs such an action with `POST /api/v1/_action/<id>` and no body. That
request checks the permission again (`403 permission_required`).

### Always present

Every HTTP response from the data-entry server carries `_actions`.
The router unconditionally stamps a Principal on each request (a
`{User: "unknown", Tool: "data-entry"}` sentinel when no header /
environment override is configured), so there is no "anonymous"
branch in production. A principal with all verbs denied receives
`_actions: {}` — same shape, all values false. A principal with
every verb granted receives `_actions` with all values true.

### How the SPA consumes `_actions`

The SPA consumes `_actions` as follows. Each write affordance
(delete button, edit button, "+ New" button, drag-drop, Del-key
handler) consults `entity._actions[verb]` and renders only when the
verdict is anything other than explicit `false`. Concretely:

- `entity._actions?.delete !== false` → render the delete button.
- `entity._actions?.update !== false` → render the edit button and
  enable drag-drop in Kanban.
- `listResponse._actions?.create !== false` → render the "+ New"
  button on list / Kanban pages.
- Absent `_actions` (non-data-entry callers, pre-rollout servers) →
  defensive render; the server still 403s on the actual write.
- Direct-URL navigation to `/form/:id/:entityId` when the loaded
  entity's `_actions.update === false` → renders a "This entity is
  not editable" message in place of the form.

In **read-only mode** (`rela-server --read-only`), entity-CRUD
controls are absent across the SPA — no "+ New", no delete buttons,
no Edit buttons, drag-drop disabled. Deferred phase-2 sites (Lua
command buttons, settings / theme / git writes, relation add/remove
inside form widgets, inline-edit buttons in related-entity cards)
remain visible and 403 at the server on click; future phases gate
them as new verbs land in the ACL primitive.

A development-mode console warning fires once per request path when
a whitelisted API response (`listEntities`, `getEntity`,
`createEntity`, `updateEntity`) omits `_actions`. Production builds
suppress it.

### The cardinal rule

**`_actions` is a UI hint, not authorization.** The server
re-authorizes every write. A client that forges
`_actions: {delete: true}` and issues DELETE still gets the same
`403` the policy would have produced. The verdict in `_actions` and the
server's write check use the same policy evaluation, so `true` means
the write succeeds and `false` means it gets `403`.

### Additive evolution

New verbs are added by appending entries to `translateVerb` (and the
corresponding `acl.Op` constants in `internal/acl/`). Older SPAs
silently ignore unknown verb keys. Removing or renaming a verb is a
breaking change requiring a major API version bump.

### Scope of the invariant

The wire-vs-policy guarantee covers HTTP write endpoints reached by
the SPA. MCP write tools, Lua write paths, and scheduler-driven
writes go through the same `entitymanager.Manager` (so they are
re-authorized) but do not consult or emit `_actions`. A Lua
automation can therefore perform a write whose corresponding
`_actions[verb]` would have been `false` for the SPA principal —
that's expected and documents the scope.

## Out of scope

- **Symmetric / inverse propagation of per-edge meta.** The current write
  path doesn't propagate at all; an independent ticket would address it if
  needed.
- **Cardinality enforcement.** `min_outgoing` / `max_outgoing` are advisory
  (surfaced via `analyze`), never enforced at write time.
- **Granular relations diff verbs** (à la GraphQL `connect`/`disconnect`).
  v1 is replacement-only at the list level + upsert at the per-edge level.
- **Cross-entity atomic updates.** A single PATCH targets one entity. The
  only atomic surface across entities is
  [`POST /api/v1/_batch`](#batch-create-_batch), and it only creates.

## Affordances: `_fields` and `_relations`

Per-entity GET responses carry two affordance maps alongside the entity
payload: `_fields` (field-level write / option verdicts) and `_relations`
(relation-type-level create / remove / meta-field verdicts). The SPA reads
these to render disabled inputs, filtered enum selects, and hidden + Add /
x buttons. Writes that contradict a verdict return 403.

### Verdict source

Verdicts come from one of three sources, selected at server startup by the
`RELA_AFFORDANCE_PROFILE` env var (tests pass the resolver directly):

| Value | Behavior |
|---|---|
| unset / empty | **Policy-backed** when `acl.yaml` declares any affordance block (`fields:` / `visible:` / `options:` / `relations:`) or a flow in `flows.yaml` declares `outside_edits:`; otherwise permissive (both wire maps emit as `{}`). |
| `none` | Permissive — both wire maps emit as `{}`. Refused at startup when `acl.yaml` declares field rules (see below). |
| `demo` | Hardcoded fixture against the `ticket` entity type — exercises every affordance code path for manual UI testing. Refused at startup when `acl.yaml` declares field rules (see below). |
| any other | Unknown — logs a warning and falls back to policy / permissive. Never panics. |

`none` and `demo` replace only the REST resolver. MCP and CLI reads still
apply the policy. So `rela-server` refuses to start when either profile is
set and `acl.yaml` declares field rules: a role `fields:`, `visible:`,
`options:` or `relations:` block, or a `client_baselines` field ceiling
(`visible:` / `redact:`). It also refuses them when a flow declares
`outside_edits:`. The error names `RELA_AFFORDANCE_PROFILE`, the
profile value, and says that acl.yaml declares field rules. Unset the
variable to apply the policy. A Configure save is refused
for the same reason, and the running server keeps serving the old
configuration. `rela-desktop` runs without an ACL, so the profiles keep
working there.

The policy-backed resolver compiles `when:` predicates from `acl.yaml` at
startup and evaluates them per entity. See the [ACL security
guide](../acl-security.md) and the [ACL overview](../acl-overview.md)
for the `acl.yaml` schema, the predicate language, and the closed-world /
cross-role semantics. The wire shape and SPA rendering below are identical
regardless of source.

### Wire shape

```json
{
  "id": "TKT-001",
  "type": "ticket",
  "properties": { /* hidden fields are OMITTED entirely */ },
  "_fields": {
    "kind": { "writable": false },
    "status": { "options": { "done": false } }
  },
  "_relations": {
    "affects":    { "creatable": false },
    "implements": { "removable": false },
    "has-planning": { "fields": { "note": { "writable": false } } }
  },
  "_redacted": ["salary"]
}
```

Both `_fields` and `_relations` are **sparse**: only entries that deviate
from the permissive default appear. An absent key in either map means
"default" — writable, all options allowed, creatable / removable. Under the
`none` profile both maps emit as `{}` (present, empty) — a closed-world
signal letting the SPA distinguish "evaluated, no deviations" from
"affordances not available" (anonymous fallback / pre-rollout server).

`_fields._content` is the verdict on changing the body. It appears as
`{ "writable": false }` when a `fields:` block applies to the row and does not
list `_content`. A PATCH whose `content` differs from the stored body then
returns 403 with rule `field-affordance:read-only:_content`. A create does not
judge the body, so the dry-run response (`?dry_run=true`, below) never carries
the key. The `201` response of a create or clone carries it under the same
condition, because it describes the new row as an update would judge it.

### Hidden fields and `_redacted`

Hidden fields are doubly invisible in the payload: their **values** are
omitted from `properties` AND they are absent from `_fields`.

Their **names**, however, are stated explicitly in `_redacted` — a list of the
properties this response withheld by field-level ACL:

```json
{
  "properties": { "status": "open" },
  "_fields": {},
  "_redacted": ["salary"]
}
```

**Never infer redaction from absence.** A property missing from `properties`
may have been redacted *or* may simply have never been set — the two are
byte-identical in the payload, and `_fields` is sparse so a plainly-writable
field is absent from it by design. Consult `_redacted`; it is the only sound
signal. (Reading absence as redaction is what made every unset property
permanently unreachable in the edit form. The SPA now renders a
configured field unless `_redacted` names it.)

`_redacted` carries the same closed-world present/absent semantics as `_fields` /
`_relations`: present (possibly empty — "evaluated, nothing hidden") on
per-entity responses, absent on list rows, which carry no write affordances.
Names are sorted.

Disclosure boundary: `_redacted` reveals property **names**, never **values**.
This is not a new disclosure — the schema endpoint already serves the
declared property names per type, and `visible:` redaction is defined as
hiding values only, making no claim to conceal which properties exist. Row-level
ACL is unaffected: whether an *entity* exists remains a genuine secret, and
`_redacted` only ever rides a response the caller was already authorized to
read.

### Write-side parity

Every relevant PATCH / POST / DELETE handler consults the same resolver as
the GET. A stale SPA client that submits a write contradicting a verdict
receives 403:

| Operation | Verdict checked | 403 `rule_id` shape |
|---|---|---|
| `PATCH /entities/<type>/<id>` with hidden field set or unset | `_fields.<name>` visibility | `field-affordance:hidden:<name>` |
| Same, with read-only field set or unset | `_fields.<name>.writable` | `field-affordance:read-only:<name>` |
| Same, with disallowed enum value | `_fields.<name>.options.<value>` | `field-affordance:enum-filtered:<name>=<value>` |
| `POST /entities/<type>/<id>/relations/<rel>` | `_relations.<rel>.creatable` | `relation-affordance:not-creatable:<rel>` |
| `DELETE /entities/<type>/<id>/relations/<rel>/<peer>` | `_relations.<rel>.removable` | `relation-affordance:not-removable:<rel>` |
| `PATCH /entities/<type>/<id>/relations/<rel>/<peer>` with non-writable meta | `_relations.<rel>.fields.<meta>.writable` | `relation-affordance:meta-read-only:<rel>.<meta>` |
| Unified `PATCH /entities/<type>/<id>` adding / removing edges or writing meta | as above | as above |

Unknown fields (declared neither in the schema nor by the resolver)
return 403 with the SAME `field-affordance:hidden:<name>` shape as
genuinely-hidden fields. This closes the side channel where an attacker
could otherwise distinguish "hidden from me" from "doesn't exist."

The 403 is the same problem document (`application/problem+json`) as for
ACL denials. `detail` gives the reason, and `rule_kind` and `rule_id` name
the rule that refused:

```json
{
  "type": "https://rela.dev/errors/forbidden",
  "title": "Forbidden",
  "status": 403,
  "detail": "field \"kind\" is not writable",
  "instance": "/api/v1/things/THING-1",
  "rule_kind": "affordance",
  "rule_id": "field-affordance:read-only:kind"
}
```

An entity the caller may not read is still answered with the uniform `404`,
never a `403`.

Audit log entries for these 403s use the existing `denied-write` op with
the `reason` field prefixed `affordance:<rule>:<path>` (vs `acl:` for true
ACL denials), so log readers can distinguish the two sources.

Read-only fields use strict 403 semantics: any presence of a read-only
field in `properties` or `properties_unset` rejects the whole PATCH,
including any writable fields in the same body. The SPA's `useAutoSave`
suppresses no-op PATCHes client-side via its `lastSeenServer` snapshot,
so no real SPA path produces a same-value PATCH; the rejection exists
for defense against hand-crafted clients.

Schema-declared `computed` properties always participate in this contract as
read-only fields, independently of ACL policy. Their materialized value is
returned for display with `_fields.<name>.writable: false`; the server derives
the value after writable input has been accepted.

### Create-mode affordances: dry-run (`?dry_run=true`)

The create form has no persisted entity to derive `_fields` from, and
verdicts can depend on the candidate's field *values* (value-dependent
`when:` predicates), so a static per-type verdict won't do. Instead the
create path is evaluated as a **dry run**:

```http
POST /api/v1/<plural>?dry_run=true
Content-Type: application/json

{ "properties": { ... }, "content": "..." }
```

The handler runs the same defaults + affordance evaluation the real
create would, against the candidate (type + supplied properties, no
persisted ID), and returns a normal per-entity response shape —
`_fields`, `_relations`, stripped hidden `properties`, and soft
`warnings` — **without persisting anything and without an audit row**
(it is a read-shaped operation).
The response is `Cache-Control: no-store` with no ETag.

Properties:

- **Advisory only.** The verdicts are a UI hint. The real create
  (`POST` without `?dry_run`) re-runs the affordance gate and is the
  sole authorization point — a client that POSTs a denied field still
  gets the 403 from the [write-side parity](#write-side-parity) table.
- **Value-dependent.** Because verdicts are computed against the
  supplied values, the SPA re-requests (debounced) as the user types so
  a field whose writability depends on another field updates live.
- **Relations not staged.** A candidate has no real ID, so edges can't
  be staged; `_relations` reflects the per-type verdict only.
- **Fail-open client.** If the dry-run request fails, the SPA renders
  the form unrestricted — the commit gate, not the hint, is the
  boundary.

The SPA create form (`DynamicForm`) consumes this to disable read-only
fields, omit hidden fields, and filter enum options, then commits only
the visible + writable keys; the server fills hidden / read-only
defaults itself (downstream of the gate).

## Transition affordances: `_transitions`

A per-entity GET response also carries `_transitions` for every property whose
type is an **enum state machine** (a `CustomType` with declared `transitions:` —
see [the schema guide](../schema.md)). It is the resolved answer to "which
moves can *this* principal make on *this* field of *this* entity right now",
computed from the same evaluation the write path enforces (guard + `when:`
precondition). The SPA renders a machine field as a status control offering only
the performable moves, rather than a plain enum select listing every value.

### Wire shape

```json
{
  "id": "TKT-001",
  "type": "ticket",
  "properties": { "status": "todo" },
  "_transitions": {
    "status": [
      { "to": "doing", "label": "Start progress", "allowed": true },
      { "to": "done",  "label": "Complete", "guard": "close",
        "allowed": false, "reason": "guard" }
    ]
  }
}
```

Each entry is one declared out-edge from the field's current value:

| Field | Meaning |
|---|---|
| `to` | Target value the move lands on. |
| `label` | Optional display text for the **move** (the action, e.g. "Start progress"). Absent → the SPA falls back to the target value's display label, then the raw value. Authored via `label:` on the transition in the schema. |
| `guard` | ACL permission the move requires; absent when unguarded. |
| `allowed` | `true` iff the principal holds the guard, the `when:` precondition holds, and the principal may write the field. |
| `reason` | Why `allowed` is false: `guard`, `precondition`, or `read-only` (a `fields:` grant or a flow's `outside_edits:` makes the field read-only for this principal). Absent when allowed. Advisory (the control shows only allowed moves, so this feeds a tooltip/CLI, not the render gate). |

`_transitions` is **keyed by every machine-typed property** — a plain enum field
has no entry, and the SPA falls back to the ordinary enum control. A machine
field in a **terminal state** (no performable out-edges) still carries its key
with an **empty list** (`"status": []`): the key's presence is what tells the SPA
"this is a state machine — render the status control (here, with no moves)"
rather than a full enum select that would offer illegal targets. The map is
**absent entirely** when the server wires no state machines (no policy /
non-machine schema / older server), the same "feature not available" signal
`_fields` uses via its own absence. Like every affordance map it is a **UI hint,
never authorization**: the write path re-enforces the transition (guard 403,
legality / precondition 422), so a stale verdict simply surfaces the existing
structured error (attempt-and-recover).

### Create is an entry, not a transition

On the create form there is no prior state to move *from*, and a machine may only
be entered at its initial value. The create dry-run
(`?dry_run=true`) therefore **locks** every machine field: it pins the property to
the machine's entry value, marks it `writable: false` in `_fields`, and omits it
from `_transitions`. The SPA renders it read-only at the initial state; the
create-commit filter drops the (non-writable) key so the server applies the
initial itself. A client cannot enter a machine at a non-initial state — the real
create rejects it regardless of the hint.

### View-section row entities

Cards/list view sections (`display: properties | list | content | cards`)
serve as a per-entity surface from the user's POV: each row is the
inline-edit target of the next interaction. Their row entities
(`V1ViewEntity`) carry **typed `_props`** (the entity's property values,
typed not display-stringified) and **per-row `_fields`** with the same
sparse semantics as `V1Entity._fields`:

```json
{
  "id": "TKT-001",
  "title": "Add login",
  "type": "ticket",
  "fields": [{"property": "status", "label": "Status", "values": ["open"]}],
  "_props": {"status": "open", "title": "Add login"},
  "_fields": {"status": {"writable": false}}
}
```

`_props` and `_fields` are hidden-property-stripped at the source: a
property hidden by the schema + ACL never appears in either map. The
two maps may diverge in one direction only — `_fields` can carry a key
absent from `_props` when the property has no stored value but a
non-default verdict (e.g. `writable: false` on an unset field). Table
sections (`display: table`) and the entry-source section keep their
existing shape; the entry section's properties + affordances ride on
the parent `entry` (`V1Entity`).

### Out of scope (this ticket)

- **List-query affordances.** `_fields` and `_relations` ride only on
  per-entity GET, the dry-run create, and view-section row entities;
  list / collection responses (`GET /entities/<type>`) keep their
  existing shape.
- **Per-link verdicts** (different verdicts for different links of the
  same relation type). Deferred — requires per-link state-dependent
  gates.
- **Staged-relation validation.** The create form's relation pickers are
  gated only at commit, not during the dry-run (no candidate ID to hang
  edges on).
- **Inline dry-run warning display.** The dry-run returns soft
  `warnings`, but the create form does not yet render them per-field;
  they still surface on the commit response.

---

## Soft delete and restore

`DELETE /api/v1/{plural}/{id}` of a whole entity is a soft delete: the
entity and its relations are hidden at once and purged after
`RELA_SOFT_DELETE_DELAY` (default 60s). Until then the entity keeps its ID
and its `unique:` values. Deleting one face (`{id}@{face}`), and deletes from
the CLI, MCP and Lua, stay immediate.

`POST /api/v1/{plural}/{id}/restore` undoes a soft delete before the purge.

| Status | Meaning |
| ------ | ------- |
| 204 | Restored. |
| 403 | The caller may read the entity but lacks the delete permission. |
| 404 | Nothing to restore, or the caller may not know it exists. |
| 409 | A `unique:` value is now held by another entity. |

Only a caller who passes the normal read gate, or who deleted the entity,
learns that it is waiting to be purged. Everyone else gets the same 404 as
for an ID that never existed.

---

## Backlinks: GET /api/v1/{plural}/{id}/mentioned-by

Lists the entities whose body mentions `{id}` as a code span holding the bare
ID, such as `` `TKT-007` ``. Code spans in fenced or indented code blocks and
inside link text do not count, and neither do relation bodies.

| Query    | Meaning |
| -------- | ------- |
| `limit`  | Page size, 1 to 200. Default 50. |
| `cursor` | The `next_cursor` of the previous page. |
| `world`  | The world to read in, as on the entity GET. |

```json
{
  "items": [
    { "id": "TKT-001", "type": "ticket", "title": "Pick a store" },
    { "id": "DOC-4", "face": "draft", "type": "document", "title": "Design" }
  ],
  "next_cursor": "DOC-4"
}
```

Items are ordered by ID. `next_cursor` is the ID of the last item, and it is
absent on the last page. Keep paging until `next_cursor` is absent.

The server reads at most 10,000 index entries per request. Sources you may not
read count toward that limit. If the limit is reached, the response has
`"truncated": true` and no `next_cursor`, and further sources are not listed.
Only a target mentioned by more than 10,000 entities you cannot read can reach
the limit.

Each source passes the same read gate as a list row, carries the title you may
see, and appears at the face the world serves. A source whose served face does
not itself mention `{id}` is left out. A hidden or missing `{id}` gets the same
404 as the entity GET. A bad `limit` or `cursor` is a 400.

### Section source

Each `_views` section carries `source`, the `source:` from its view config:
`entry` for a section that shows the entry itself, else the name of the
collection it shows. The web app places a channel type with `placement:
above_relations` before the first section whose source is not `entry` (see
Channel placement in the data-entry guide).

### Relation fields in a section

A `relation:` field in a `properties` section is an entry of the section's
`fields` with `relation` instead of `property`:

| Field | Meaning |
| ----- | ------- |
| `relation` | The relation's own name, also when the field is incoming. |
| `targets` | The readable entities at the other end, as `{id, title, style?}`. Omitted when there are none. |
| `styleFrom` | The `style_from` property. Omitted when not set. |
| `direction` | `"incoming"` when the field shows edges that end at the entry. Omitted on an outgoing field. |
| `creatable`, `removable` | Whether the caller may add and remove edges of an incoming field. Always present on an incoming field, omitted on any other. |

`creatable` and `removable` follow the same checks as the write, including
`relation_grants`. They are `false` when the server cannot decide: the relation
has no inverse, the read is of a past version, or the answer depends on the
entity picked. `creatable` covers every source type of the relation: it is
`false` when one of them is refused, although an `add` of an allowed type
succeeds. `removable` covers the edges in `targets`. For an outgoing field, use
the entry's `_relations`.

Both cover permission, not cardinality. On a field that already has
`max_incoming` sources, `creatable` can be `true` while an `add` alone is
refused with `422`. To replace a source, send `remove` and `add` in one PATCH.

To change an incoming field, PATCH the entry with the relation's inverse name,
which `_schema` gives as `inverse.id`:

```json
{"relations": {"assignee": {"add": [{"type": "person", "id": "PER-1"}]}}}
```

An `add` needs `type` and `id`; a `remove` needs only `id`. The entries of
`targets` carry no `type`, and a `remove` does not need it:

```json
{"relations": {"assignee": {"remove": [{"id": "PER-1"}], "add": [{"type": "person", "id": "PER-2"}]}}}
```

### Backlinks in a view

A view can collect backlinks with a `mentioned_by` traverse step and show them
in a section of its own (see the data-entry guide). The `_views` response then
carries three extra fields:

| Field | Where | Meaning |
| ----- | ----- | ------- |
| `hideMentionedByPanel` | response | `true` when the page should leave out the built-in panel: the view collects backlinks, or `entity_views.<type>.mentioned_by_panel` is `false`. Omitted otherwise. |
| `hideMentionedByID` | response | `true` when `entity_views.<type>.mentioned_by_hide_id` is set: the panel leaves the entity ID off its rows. Omitted otherwise. |
| `hide` | section | What the section leaves off: `"type"` for `hide_type` and `"id"` for `hide_id` (row parts), `"empty_fields"` for `hide_empty_fields` (fields without a value; every field is still sent). Presentation only. Omitted when empty. |
| `incomplete` | section | `true` when the section's backlinks collection holds only part of the matching sources. Omitted otherwise. |
| `entityType`, `columns` | `groups[]` | Set on each group of a `columns_by_type` table. The group's rows are of `entityType`, and their cells are positional over the group's `columns`. |

`incomplete` is set when more than 200 readable sources match, or when the
backlink scan reaches its 10,000-entry limit. The second case is the same
accepted signal as `truncated` above. `incomplete` differs from a nested
section's `truncated`, which is never set by a budget.

---

## Data-entry API: GET /api/v1/_apps/{id}/{path}

Serves a custom app's files for embedding in a sandboxed iframe. See the
"Custom apps" section of `docs/data-entry.md` for the authoring model and the
`rela.*` bridge surface.

```http
GET /api/v1/_apps/ticket-counter/            → the app's index.html
GET /api/v1/_apps/ticket-counter/app.js      → a sibling file from apps/ticket-counter/
GET /api/v1/_apps/ticket-counter/_rela.js    → the bridge SDK (reserved path)
```

- `{id}` must match `^[a-z0-9_-]{1,64}$` (else `400`).
- An app is the folder `apps/{id}/` containing `index.html` (folder-discovered,
  no config registry). A bare `/_apps/{id}` (no trailing slash) `301`-redirects
  to `/_apps/{id}/` so relative asset URLs resolve. An unknown app, or an entry
  that doesn't exist / escapes the app directory, returns `404`.
- `{path}` is resolved within `apps/{id}/` traversal-resistant (`..`,
  absolute, symlinks rejected). Content-Type is inferred from the extension.
  Reserved: `_rela.js` is served from the server (the bridge SDK), and the app
  cannot shadow it or serve any other `_`-prefixed entry.
- Every response carries a **path-scoped CSP header** — resource directives
  scoped to `/api/v1/_apps/{id}/` (not `'self'`), `connect-src 'none'`,
  `form-action 'none'`, `frame-ancestors 'self'` — plus
  `X-Content-Type-Options: nosniff`. This (not origin isolation) is what
  confines the app to its own files + the `MessageChannel` bridge.

There is **no new ACL verb** for apps: an app inherits the logged-in user's
permissions, so its reads/writes are gated exactly as the SPA's own.

---

## Attachments (`_attachments`)

A `file`-type property holds a binary attachment (image, PDF, …). The
bytes are stored by the backend keyed to `(entity id, property)`; the
property value in `properties` is the stored path string, which clients
should treat as opaque — use `_attachments` and the download endpoint
instead.

A `file` property can hold one attachment (the default) or several, when
its schema `max` is set above 1 (see `docs/schema.md`).

On an entity type with faces, `{id}` in every route below is an address,
such as `POL-1@draft`. The bytes are stored once per entity and shared by
its faces, but each face lists and serves only the files its own property
value names. A file uploaded on `POL-1@draft` is therefore not visible
through `POL-1@published` until a copy carries the reference. A write with a
bare id of a faced entity is refused with `422 face_required`. The ACL grant for the
addressed face applies: `update` on `policy@draft` to upload or delete,
`read` on it to download.

Only the attachment endpoints change a file property's value. A `PATCH` or
`PUT` of the entity that changes a file value, or clears it, fails with
`422`. A save that sends the current value back unchanged, or leaves the
property out, succeeds. The value is what grants a face its files, so an
ordinary write could otherwise point one face at another face's file.

### Metadata on per-entity GET

Per-entity responses carry an `_attachments` map keyed by property name.
The value is **always a list** — even a single-attachment property reports
a one-element array, matching how `list:` properties and `_relations` are
always arrays. Only `file` properties that actually carry a file appear.
Same closed-world present/absent semantics as `_fields` / `_relations`: present
(possibly empty) on every per-entity response (GET, PATCH, POST create,
clone), absent on list rows.

```json
{
  "id": "TKT-001",
  "type": "ticket",
  "properties": {
    "screenshot": "attachments/TKT-001/screenshot/shot.png",
    "docs": [
      "attachments/TKT-001/docs/a.pdf",
      "attachments/TKT-001/docs/b.pdf"
    ]
  },
  "_attachments": {
    "screenshot": [
      { "id": "shot.png", "filename": "shot.png", "size": 20480,
        "contentType": "image/png",
        "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
        "href": "/api/v1/tickets/TKT-001/_attachments/screenshot/shot.png" }
    ],
    "docs": [
      { "id": "a.pdf", "filename": "a.pdf", "size": 1024,
        "contentType": "application/pdf",
        "href": "/api/v1/tickets/TKT-001/_attachments/docs/a.pdf" },
      { "id": "b.pdf", "filename": "b.pdf", "size": 2048,
        "contentType": "application/pdf",
        "href": "/api/v1/tickets/TKT-001/_attachments/docs/b.pdf" }
    ]
  }
}
```

`id` is the file's identifier within the property (its normalized file
name) — used to build the per-file download/delete URL. `contentType` is
inferred from the filename extension (the store does not persist it on
every backend). `size` is in bytes. `sha256` is the lowercase hex SHA-256
hash of the stored bytes; it is left out only when the server could not read
the file to hash it. The `properties` value is a scalar
path for a single-cap property and a list of paths for a multi-cap one;
treat both as opaque and use `_attachments` instead.

### Download endpoint

Clients fetch the bytes via the `href` from each `_attachments` entry —
treat it as opaque. The URL shape below documents what the server emits;
do **not** hand-build it from the property path string or `(id, property,
fileName)`.

```text
GET <_attachments[property][i].href>
  == GET /api/v1/{plural}/{id}/_attachments/{property}/{fileName}
```

Streams one attachment's bytes. **Access inherits the owning entity's read
permission** — a caller who cannot read the entity gets `404` (never
`403`, and byte-identical to a genuinely missing attachment, so existence
is not leaked). `fileName` must be a name the addressed face's own file
property holds; the bytes resolve through that value's storage key, never
from a caller-supplied path, so there is no path-traversal surface and a
renamed entity resolves by its current id.

Response headers: `Content-Type` (inferred from the filename),
`Content-Disposition: inline; filename="…"` (sanitized), plus
`X-Content-Type-Options: nosniff` and a `Content-Security-Policy: sandbox`
so user-supplied bytes (e.g. an SVG/HTML payload) cannot execute as stored
XSS in the app origin.

### Upload endpoint

```text
PUT  /api/v1/{plural}/{id}/_attachments/{property}
POST /api/v1/{plural}/{id}/_attachments/{property}
```

The file travels in one of two forms, chosen by `Content-Type`:

- **`multipart/form-data`** with a single `file` field. The browser SPA
  uses this.
- **Any other content type: the request body is the file.** The file name
  comes from the `filename` query parameter or, failing that, the
  `filename` parameter of a `Content-Disposition` header. A raw body with
  neither answers `400 missing_filename`. This is the form for `curl -T`
  and for generic OpenAPI clients such as restish, which need no multipart
  envelope:

  ```sh
  curl -T shot.png -H 'Authorization: Bearer …' \
    'https://rela.example/api/v1/tasks/TASK-1/_attachments/evidence?filename=shot.png'
  ```

A raw body is stored as sent, so one with a `Content-Encoding` other than
`identity` answers `415 unsupported_content_encoding`. The declared content
type of a raw body is not trusted. The upload policy
inspects the bytes and the name, the same as for a multipart file. The name
is reduced to its base name in both forms, so a path in it is dropped.

The response is the updated entity (its `_attachments` reflects the new
file). Behavior depends on the property's `max`:

- **`max == 1`** (default): the upload **replaces** the existing file.
- **`max > 1`**: the upload **appends**, up to `max`. A file whose
  (normalized) name the face already holds is **auto-suffixed**
  (`report.pdf` → `report (1).pdf`) so it never overwrites a sibling. Only
  the addressed face's names count: another face's file of the same name
  has its own bytes. Uploading past the cap returns `409 attachment_limit`.

Concurrent uploads and deletes to the same property take turns, so the cap
and the replace hold under concurrency. The write permission is checked again
when a write's turn comes, so a permission revoked during a slow upload still
stops it. Upload bytes are received before the wait starts, so a slow upload
never holds up another writer.

A write answers `503 attachment_busy` with `Retry-After: 1` when it waits more
than 60 seconds for its turn, or when the server is already handling its
maximum number of concurrent uploads (4 per process). Nothing was written, and
the client may retry.

**Access inherits the owning entity's `update` permission** — an
attachment write mutates the entity, so it is authorized as an `update`,
re-checked server-side **before any bytes are written** (a deny never
orphans a file). A caller who cannot read the entity gets the same uniform
`404` as the read path; a caller who can read but not update gets `403`.
A `fields:` policy applies as on `PATCH`: a file property the caller may
not write is refused with `403` and `rule_kind: affordance` before any bytes
are written.

Size limits: the request is capped at ingress (`413 attachment_too_large`,
`application/problem+json`) by a default of 64 MiB, overridable per
deployment via the data-entry config key `app.max_attachment_bytes`. Every
store backend also enforces `store.MaxAttachmentBytes` as a backstop, so no
storage path is ever unbounded. A raw body over the cap is refused on its
`Content-Length` before it is read, or when the cap is crossed if it has
none. Other failures: `400` for a malformed multipart body, a missing `file`
field or a raw body without a file name; `422` for a validation failure
when persisting the property.

### Delete endpoint

```text
DELETE /api/v1/{plural}/{id}/_attachments/{property}/{fileName}
```

Removes one file from the addressed face's property and returns `204`.
Idempotent: deleting a file the face does not reference changes nothing
and succeeds. Same `update`-permission inheritance as upload. The property
is persisted first. The bytes are removed afterwards, and only when no
other face of the entity still references the file, so a failure leaves
unreferenced bytes rather than a property pointing at a missing file.
Deleting a whole face also removes the bytes no remaining face references.

## Piles (`/_piles`)

A pile is a private, named list of entity references kept per user.
Piles live outside the graph: they have no entity type, no audit record and no
versioning. Only the owner can read a pile. Scripts, automations and MCP tools
may add to another user's pile, but cannot read it (see the Lua and MCP guides).

Every route needs an owner identity. A request with no usable identity (the
`unknown` principal or a `system:*` one) gets 403. `GET /_sidebar` reports this
as `piles_available`, and carries the operator's `piles:` block from
`app.yaml` (`actions`, `export`, `toggles`).

The schema may declare piles every user has (its top-level `piles:`). `GET
/_piles` creates any the user does not hold yet and lists them first, in schema
order. A declared pile is `locked`: PATCH and DELETE answer 409 `pile_locked`.

### Shapes

```ts
interface PileSummary {
  id: string       // "PIL-XXXXXXXX"
  name: string     // 1-80 characters, unique per owner ignoring case
  icon: string     // one of the `icons` that GET /_piles returns
  count: number    // items this principal can read, in the request's world
  created: string  // RFC 3339
  updated: string
  // Declared piles only:
  key?: string               // the schema key
  locked?: boolean
  read_state?: boolean
  auto_read?: boolean        // items become read when the owner opens them
  unread?: number            // readable unread items
  addresses?: string[]       // readable items, for a toggle's state
  unread_addresses?: string[]
}

interface PileItem {
  id: string       // bare entity id
  face: string     // "" for the implicit face
  address: string  // "ID" or "ID@face"; use it for links, removal and actions
  type: string
  title: string    // redacted like any other header
  added?: string   // RFC 3339
  read?: boolean   // on a pile with read state
  actor?: string   // who caused it: the person's title, or a login
  reason?: string  // the declared reason's text
}

interface Pile extends PileSummary {
  items: PileItem[] // stack order, readable items only
}
```

### Routes

| Method | Path | Body | Success |
| --- | --- | --- | --- |
| GET | `/_piles` | | 200 `{piles: PileSummary[], icons: string[]}`, oldest pile first |
| POST | `/_piles` | `{name, icon?, items?: string[]}` | 201 `Pile` |
| GET | `/_piles/{id}` | | 200 `Pile` |
| PATCH | `/_piles/{id}` | `{name?, icon?}` | 200 `Pile` |
| DELETE | `/_piles/{id}` | | 204 |
| POST | `/_piles/{id}/items` | `{items: string[]}` | 200 `{added: number}` |
| POST | `/_piles/{id}/items/_move` | `{item: string, before?: string, after?: string}` | 204 |
| POST | `/_piles/{id}/items/_remove` | `{items: string[]}` | 204 |
| POST | `/_piles/{id}/items/_read` | `{items: string[]}` | 204 |
| POST | `/_piles/{id}/_read_all` | | 204 |
| POST | `/_piles/_read` | `{items: string[]}` | 204; marks the opened items read on every `auto_read` pile |
| GET | `/_piles/{id}/_export?transform=<name>` | | a file, like a list export |

`items` holds addresses (`ID` or `ID@face`), at most 500 per request. Reads
accept `?world=`; writes refuse it.

A personal pile with `movable: true` supports `_move`. Send the item's
address and exactly one different neighbor
in `before` or `after`. Use the addresses returned by this pile, including
any face. Both items must be readable by the owner. Missing and hidden
items give the same 404. Declared piles keep their automatic order.
Moving an item preserves the time it was added and affects only this pile.

Limits: 50 piles per user and 500 items per pile. An add that goes past 500
drops items from the bottom in the current pile order. A push from another user never drops items: it adds
only what fits.

### What a response never reveals

- A hidden item is left out of every read: the item list, `count`, `_position`
  and the export. It stays on the pile and comes back if access returns.
- `_remove` and `_read` answer 204 whether or not an address was on the pile,
  hidden or deleted.
- `actor` is left out when the owner cannot read the person who caused the
  item.
- A pile id that belongs to another user gets the same 404 as one that never
  existed.
- `item_not_found` does not say which address failed.

### Errors

Errors are `application/problem+json` documents. The last segment of `type`
names the error.

| Status | Error | When |
| --- | --- | --- |
| 400 | `invalid_request` | bad JSON, a bad name or icon, more than 500 items, marking read on a pile without read state |
| 403 | `no_owner` | no owner identity |
| 404 | `pile_not_found` | an unknown, malformed or foreign pile id |
| 404 | `item_not_found` | an added address does not exist or cannot be read |
| 404 | `unknown_transform` | the transform is not registered, or not in `piles.export` |
| 409 | `pile_limit` | the 51st pile |
| 409 | `pile_name_taken` | the name is in use, ignoring case |
| 409 | `pile_locked` | renaming, re-iconing or deleting a declared pile |
| 409 | `ambiguous_address` | a bare id of a faced type; the detail names the faces |
| 413 | `body_too_large` | the body is too large |

A bare id of a faced type gets 409 even when the type has one face today, so a
write that works now keeps working when a second face is published.

### Stepping through a pile

`GET /_position` takes a scope `{"source": "pile", "pile": "<pile id>"}` with no
other fields. In a pile scope, `id` may be an `ID@face` address, and `prev` and
`next` carry an `address`. The SPA links pile items as
`/entity/<type>/<address>?from=pile&pile=<id>`.

## Leases (`_lease`, `/_leases`)

A lease is an advisory claim that says "this person or agent is working on this
entity until this time". Leases do not block writes. They tell
other people and agents that someone is busy, so they can pick other work. The
same leases are served over MCP (`claim_entity`, `renew_lease`,
`release_lease`, `list_leases`).

A lease covers the whole entity: every face of it. It lasts 15 minutes unless
the claim names another duration (30 to 3600 seconds). The holder renews it
before it expires, or releases it when done.

### Routes

| Method | Path | Body | Success |
| --- | --- | --- | --- |
| POST | `/{plural}/{id}/_lease` | `{ttl_seconds?, label?, status?}` | 201 `{lease_id, token, expires_at}` |
| POST | `/_leases/renew` | `{lease_id, ttl_seconds?, status?}` | 200 `{token, expires_at, status?}` |
| POST | `/_leases/release` | `{lease_id}` | 204 |
| GET | `/_leases` | | 200 `{data: [{id, since, expires_at, status?, label?}]}` |

- `{id}` is an address: `ID`, or `ID@face` for a type with faces. The lease
  covers every face either way.
- `label` tells apart agents that run as the same user: up to 32 letters,
  digits, `_`, `.` or `-`.
- `status` is a short note of at most 140 characters, without control
  characters. Everyone who can read the entity sees it. On renew, an absent
  `status` keeps the current one and `""` clears it.
- `lease_id` is the secret that renews and releases the lease. The claim
  answer is the only response that carries it. Keep it out of URLs and logs.
- `token` is a fencing token that grows with every claim. A renew keeps it.
- `expires_at` and `since` are RFC 3339 times.
- `GET /_leases` lists the caller's own live leases, oldest first, on entities
  the caller can read now. It never carries a lease id.

Every lease route accepts a request without a browser origin and without a
cookie, so a script or agent can claim, renew and release over HTTP. A request
that carries a cookie needs a same-origin `Origin`, as on the other routes.
Renew and release need the secret `lease_id`, and the list returns only your
own leases, so a cross-site page gains nothing from them. The routes are in
the OpenAPI spec.

### Who may claim

A claim needs read access to the entity and then update access to the face
the address names. The order matters:

- An entity the caller cannot read gets the same 404 as one that does not
  exist, with the same body as `GET /{plural}/{id}`. So does an entity of
  another type than `{plural}`, and a server without leases.
- A caller who can read but not update gets 403. The body names no holder.
  When `_actions.update` is `false` on the entity, a claim is refused.
- A bare id of a type with faces gets 422 `face_required`, as a `PATCH` does.

A renew checks read and update access again. When the caller lost either, the
lease is released and the renew answers `lease_lost`.

### `_lease` on responses

The single-entity GET, every list row and the `entry` of a view
(`/api/v1/_views/{type}/{id}`) carry `_lease` while someone holds the entity:

```ts
interface EntityLease {
  user: string
  tool: string
  label?: string
  since: string   // RFC 3339
  status?: string // free text the holder wrote; show it as text, never as HTML
}
```

`_lease` is absent when nobody holds the entity. It is set after the read
gate, so a row the caller cannot read never shows one. No other response
carries it: not view sections, includes, history or search.

`_lease` has no expiry, so a plain renew changes no response. A live
subscription gets `live:changed` when a lease is claimed, released or expires,
and when its status changes.

A list page reads the leases of all its rows at once, so `_lease` costs the
same at any page size.

### ETag

The ETag does not cover `_lease`, so a claim does not make the holder's
`If-Match` fail. When the server has leases, the entity GET never answers 304:
a copy cached before a claim or a release would show the wrong lease. The ETag
is still sent, and a claim or release does not change it.

### Errors

Errors are `application/problem+json` documents. The last segment of `type`
names the error.

| Status | Error | When |
| --- | --- | --- |
| 400 | `invalid_request` | bad JSON, an unknown field, data after the JSON object, a malformed `lease_id`, a bad label or status, `ttl_seconds` out of range |
| 403 | `forbidden` | read access without update access (the write path's 403 body) |
| 403 | `no_principal` | no signed-in user |
| 404 | `not_found` | the entity does not exist, cannot be read, or is of another type |
| 409 | `lease_held` | someone holds the entity; the body adds `holder {user, tool, label?}`, `since`, `expires_at` and `status?` |
| 409 | `lease_lost` | renew of a lease that expired, was released, belongs to someone else, or whose entity was deleted or became unreadable |
| 409 | `lease_limit` | the caller holds 32 live leases as this user through this tool (data-entry or MCP); every session and agent of that user through the same tool shares the cap |
| 413 | `body_too_large` | the body is over 4 KiB |
| 422 | `face_required` | a bare id of a type with faces |
| 503 | `lease_store_full` | the server holds 2048 live leases; `Retry-After: 30` |

A claim on an entity you already hold is `lease_held` naming you: renew
instead. Release answers 204 whether or not the lease existed, so it says
nothing about other people's leases.

## Batch create (`/_batch`)

`POST /api/v1/_batch` creates several entities and the relations between them
in one store transaction. Either everything is
written, or nothing is. It only creates: it does not update or delete.

### Availability

Only a store that rolls back a failed transaction serves the endpoint: the
SQLite and PostgreSQL builds. The markdown-file and memory stores answer 501
`atomic_batch_unsupported`, because a failure there would leave part of the
batch written. `GET /api/v1/_schema` says which applies:

```json
{ "capabilities": { "atomic_batch": true } }
```

The value is fixed when the server starts.

### Request

```json
{
  "entities": [
    { "ref": "t", "type": "ticket", "properties": { "title": "Fix login" } },
    { "ref": "f", "type": "feature", "properties": { "title": "Login" } }
  ],
  "relations": [
    { "from": { "ref": "t" }, "type": "implements", "to": { "ref": "f" } },
    { "from": { "id": "TKT-001" }, "type": "blocks", "to": { "ref": "t" } }
  ]
}
```

- An entity has a `type`, and optionally `ref`, `properties`, `content`,
  `face`, `prefix`, and `id` (only for a type with manual ids). The server
  assigns every other id.
- `ref` is a name for the entity within this request. It must be unique.
- A relation end is either `{"ref": ...}`, an entity of this request, or
  `{"id": ...}`, an existing entity. A `from` that is an existing entity may
  add `face` for a content-scoped relation. A relation carries no properties.
- At most 100 entities and relations together, and a body of at most 1 MiB.
  Both limits are fixed.
- Unknown fields are refused. The request cannot skip automations.

### Checks

Every operation is checked as the caller before anything is written, with the
checks a single create runs: create access, the field gates, the relation
gates, the schema, and whether the relation type allows the two entity types.
One refusal fails the whole batch.

An existing end you cannot read is treated exactly like one that does not
exist: both answer 422 `target_not_found` with the same body.

### Response

200 lists every created entity and relation in request order:

```json
{
  "entities": [
    { "index": 0, "ref": "t", "id": "TKT-7Q2M", "entity": { "...": "..." } },
    { "index": 1, "ref": "f", "id": "FEAT-K3P9", "entity": { "...": "..." } }
  ],
  "relations": [
    { "from": { "id": "TKT-7Q2M" }, "type": "implements", "to": { "id": "FEAT-K3P9" } },
    { "from": { "id": "TKT-001" }, "type": "blocks", "to": { "id": "TKT-7Q2M" } }
  ]
}
```

- A created relation has the request's shape, with both ends named by `id`.
  `from.face` is the tail face when the edge has one.

- `entity` is the created entity with the properties you may read, as a GET
  shows them. It carries no relations, rollups or affordances. It is absent
  when you may create that type but not read it.
- `warnings` lists soft validation findings, as on a single create. Like
  `entity`, it is absent when you may not read the row.
- Automations, cascades, notifications and the audit log run after the
  commit. They are not part of the transaction. When one fails, the entity
  carries `follow_up_error: "follow_up_failed"`. The batch stays committed.

### Errors

Errors are `application/problem+json`. `operation` names the operation the
error is about, as `{kind: "entity" | "relation", index, ref?}`. Where a field
is at fault, `errors[0].source.pointer` is a JSON pointer into the request,
for example `/relations/1/to/ref`.

| Status | Error | When |
| --- | --- | --- |
| 400 | `invalid_json` | bad JSON, an unknown field, or data after the JSON object |
| 400 | `batch_invalid` | no operations or more than 100, a duplicate or unknown `ref`, an end with both or neither of `ref` and `id`, or a `face` where none is allowed |
| 403 | `forbidden` | an operation is not allowed; `rule_kind` and `rule_id` name the rule |
| 409 | `conflict` | an `id` is already taken, or the batch creates the same relation twice |
| 413 | `body_too_large` | the body is over 1 MiB |
| 422 | `target_not_found` | an existing end does not exist or you cannot read it |
| 422 | `validation_failed` | an unknown type, a bad face or id option, or a schema violation |
| 500 | `batch_failed` | a store fault; nothing was written, so the batch can be retried |
| 422 | `face_required` | a faced type needs a face |
| 422 | `source_type_not_allowed`, `target_type_not_allowed` | the relation type does not allow that entity type at that end |
| 501 | `atomic_batch_unsupported` | the store cannot roll back |

Like the data routes, the endpoint accepts a request without a browser origin
and without a cookie, so a script or agent can call it. A request with a
cookie needs a same-origin `Origin`. The route is in the OpenAPI spec. There is
no MCP tool for it.

## Reconcile (`/_reconcile`)

`POST /api/v1/_reconcile` is the server side of rela-to-rela sync.
A peer compares its copy with this server by
range: it asks for the count and fingerprint of a range of elements, and
lists the range only where the fingerprints differ. The endpoint only reads.

An **element** is one row as you see it: an address and a view hash. An
entity's address is `type/id`, or `type/id@face` for a non-default face. A
relation's address is its key, `from--type--to`. The view hash is the
SHA-256 digest of the row with the fields you may not see removed, as 64 hex
digits. A **fingerprint** is the sum of the
element fingerprints of a range modulo 2^128, so it is 32 hex digits.
Elements are ordered by address, compared bytewise.

### Request

```json
{
  "ranges": [
    { "kind": "entity", "entities": ["ticket", "feature"], "op": "fingerprint" },
    { "kind": "entity", "entities": ["ticket"], "lo": "ticket/", "hi": "ticket/TKT-5",
      "op": "list", "limit": 500 },
    { "kind": "relation", "entities": ["ticket", "feature"], "relations": ["implements"],
      "op": "fingerprint" }
  ]
}
```

- `kind` is `entity` or `relation`. A range never mixes the two.
- `entities` names the entity types in scope. A relation range also needs
  it: a relation is in the range only when both of its ends are of these
  types and you may read both. Each relation type must have a type of each
  end in `entities`; otherwise the range could never hold a row, and is
  refused.
- `relations` names the relation types of a relation range. An entity range
  has none.
- `lo` is the inclusive lower bound and `hi` the exclusive upper bound. A
  missing `lo` starts at the beginning; a missing `hi` runs to the end.
- `after` is an exclusive lower bound, used instead of `lo` to resume a
  list: pass the `last` of the previous answer. It counts as one byte longer
  than it is against the bound limit, and an `after` at or past `hi` is
  refused like a `lo` above `hi`.
- `op` is `fingerprint` or `list`. A list takes a `limit` of 1 to 2000; a
  fingerprint takes none.
- A type name must be declared and appear once per range. A bound is at
  most 4096 bytes of UTF-8 with no NUL, and `lo` may not be above `hi`.
- At most 32 ranges, 256 type names over all ranges, 2000 listed rows over
  all ranges, and a body of 512 KiB. Unknown fields are refused.

### Response

200 has one result per range, in request order:

```json
{
  "ranges": [
    { "status": "ok", "count": 412, "fingerprint": "9f0c...e1" },
    { "status": "ok", "elements": [{ "address": "ticket/TKT-001", "hash": "4b1d...07" }],
      "last": "ticket/TKT-001", "more": false },
    { "status": "too_large" }
  ]
}
```

- `ok` answers the range. A fingerprint carries `count` and `fingerprint`.
  A list carries `elements`, `last` and `more`.
- A list can hold fewer elements than `limit`, even none, while `more` is
  true: a row that changed or became hidden between the two reads is left
  out. Resume with `after` set to `last`, never to the last element.
- `too_large` means the range holds more than 2000 rows the server must hash
  one by one. Split it: by type first, then by address. On a database
  server that is still filling its stored hashes after an upgrade, a range
  can answer `too_large` and later `ok`.
- `not_run` means the request reached its 15-second deadline before this
  range. Ask for it again.

The answer is yours: another principal sees other rows and other hashes.
The response is never cached.

### Errors

Errors are `application/problem+json`. A failed range fails the whole
request; nothing is answered.

| Status | Error | When |
| --- | --- | --- |
| 400 | `invalid_json` | bad JSON, an unknown field, or data after the JSON object |
| 400 | `invalid_reconcile_request` | a bad range, an undeclared or repeated type, or a limit exceeded; `detail` names the range and the reason |
| 401 | `unauthenticated` | no identity |
| 413 | `body_too_large` | the body is over 512 KiB |
| 422 | `relation_meta_gated` | the policy can hide a meta field of the relation type, which ranges do not support yet |
| 429 | `too_many_requests` | your rate limit; wait `Retry-After` seconds |
| 501 | `reconcile_unavailable` | this server does not serve element ranges |
| 503 | `reconcile_busy` | too many reconcile requests are running; wait `Retry-After` seconds |

Each principal may start 2 requests a second, with a burst of 20, and run 2
at a time. The server runs 4 at a time. These limits are fixed.

The request is answered in the default world. Like the data routes, the
endpoint accepts a request without a browser origin and without a cookie,
so a peer can call it; a request with a cookie needs a same-origin `Origin`.
The route is in the OpenAPI spec.

## Remote sync (`/_remotes`)

These routes show the remotes in `.rela/remotes.yaml` and let a person act on
their conflict lists. They do the same as `rela remote
conflicts`, `rela remote resolve` and `rela remote link`. They never start a
sync: the next scheduled pull applies a decision.
[Two-way sync](../remote-sync-two-way.md#the-conflict-list) explains the
conflict list itself.

### Routes

| Method | Path | Body | Success |
| --- | --- | --- | --- |
| GET | `/_remotes` | | 200 `{data: [RemoteSummary]}` |
| GET | `/_remotes/{name}/conflicts?page=&per_page=` | | 200 `{data, total, page, per_page, counts}` |
| POST | `/_remotes/{name}/conflicts/_resolve` | `{local, field?, take}` | 200 `{changed}` |
| POST | `/_remotes/{name}/conflicts/_dismiss` | `{local, field?}` | 200 `{changed}` |
| POST | `/_remotes/{name}/conflicts/_link` | `{local, address}` | 200 `{changed}` |

- Every route needs the `remote:sync` permission. Without it the answer is
  403 `permission_required`, which names the permission.
- A summary holds the remote's settings, its run health (`last_run`,
  `next_run`, `next_retry`, `running`, `failures`) and two counts: `linked` and
  `conflicts.{total, by_reason}`. `credential_kind` says where the credential
  is read from (`env`, `file` or `secret`). The credential's name and value are
  never sent. Durations are in seconds.
- An entry has `reason` (`both_changed`, `refused`, `uncertain`,
  `superseded` or `remote_deleted`), and for a `latest` rule that held, a `fallback`
  (`time_withheld`, `time_untrusted` or `same_time`). A refused or uncertain
  push has `cause` and `status` instead of the remote's error text.
- A superseded entry has `superseded.lost_value_kept`. It is `false` when the
  list did not keep the overwritten value, as under `superseded_retention: 0`.
- `local` names the local row: an entity id, or the relation key
  `FROM--type--TO`. `field` is empty for a row-level entry, such as an
  uncertain create.
- `take` is `local` or `remote`. Taking the local side of an uncertain create
  sends the row again. If the first create did reach the remote, that makes a
  second copy there; use `_link` with the remote row's `type/id` instead.
- The bodies are strict: an unknown key or a missing field is a 400.

### What a response never reveals

Every entry and count is gated by the caller's read access, after the
`remote:sync` check:

- An entry is shown only when the caller can read its local row and, for a
  field entry, the field. A relation entry needs both endpoints readable.
- `total`, `counts`, `linked` and `conflicts` count only the entries the
  caller can see. They are computed per request and never cached.
- A POST that names a hidden entry gets the same 404 as one that does not
  exist.
- `_actions` on each entry says which of `resolve_local`, `resolve_remote`,
  `dismiss` and `link` the caller may take. The POST asks the same question.
  `resolve_remote` also needs update access to the local row and write access
  to every field the entry names, because the next pull writes them. `link`
  needs the same rights, on every field the create tried to send, because
  the next sync merges the remote row into the local one.
- On a `remote_deleted` entry, `resolve_remote` needs the delete right on
  the local row or relation instead of update access, because the next pull
  deletes it. It is refused for an entity of a faced type.

### Errors

| Status | Type | When |
| --- | --- | --- |
| 400 | `invalid_request` | The body is malformed or names the wrong keys |
| 403 | `permission_required` | The caller lacks `remote:sync` |
| 403 | `forbidden` | `take: remote` or a link without edit rights on the local fields, or `take: remote` on a `remote_deleted` entry without the delete right |
| 404 | `not_found` | No such remote, or no entry the caller may read |
| 409 | `invalid_state` | The entry's reason does not admit the action, or the link address is refused |
| 409 | `remote_busy` | A sync or another change holds the remote; try again |

Each POST is written to the audit log as `remote-resolve`, `remote-dismiss` or
`remote-link`, with the entry's row and no values.

The routes are a browser surface. Like the git routes, they are not exempt
from the same-origin check and are not in the OpenAPI spec. Use the `rela
remote` commands from a script.

## Audit reads: `_changes` and `_audit`

Both routes exist only on the database builds. On the filesystem build they
answer 404, and `GET /api/v1/_sidebar` reports `audit.changes` and
`audit.global` as false. Both page newest first with `?limit=` (1 to 200,
default 50; otherwise 400 `invalid_limit`) and `?before=`, the `next_before`
of the previous page (otherwise 400 `invalid_cursor`). `next_before` is
absent on the last page.

`GET /api/v1/_changes/{type}/{id}` returns
`{changes: [...], next_before?, world_face_absent?, titles?}`. The address resolves
as `_history` does: the uniform 404 for an entity the caller cannot read, a
wrong type, or a deleted entity without `history:read`. Each entry is
`{seq, time, op, subject?, before?, after?, user?, tool?, summary?, trigger?, content_changed?}`.
`content_changed` is `true` on an update whose record says that the body
changed, and absent otherwise. An update recorded before this field existed
never has it, except a body rewrite made by a rename, which always has it. The
`summary` of such an older update is `updated` when it changed no property. A
`summary` does not name the body change. It names no property that the record
holds only in part (see the audit log guide). Records that name another entity
the caller cannot read are left out, and so are records of `_` relation types
and updates of only hidden or `_` properties that did not change the body, so a
page can be shorter than `limit` while `next_before` is set.
`titles` maps the ids of the other entities a page names, and each record's
`user` when it is an entity id, to their titles as the caller sees them; an
id it leaves out shows as the id. Reserved (`system:`, `integration:`) and
webhook users are never looked up.
`audit.changes` is true whenever the route exists.

`GET /api/v1/_audit` returns `{records: [{seq, record}], next_before?}`,
where `record` is the stored audit record, unredacted. It needs `audit:read`
under an ACL policy; otherwise it answers 403 `permission_required`.
`audit.global` reports whether the caller holds it. Each page served writes
an `audit-read` audit record.

## Manual list order: POST /api/v1/_list_order

Moves one row of a list with `order: manual` in the caller's own order.
See "Manual order" in the data-entry guide for the
configuration.

A list read shows the caller's order when it names the list in `list_id` and
sends `manual_order=1`. Its `meta.manual_order` is then true, if the caller
is a user who can hold an order. An anonymous caller sees the list sort. Without the
parameter the read is sorted as usual.

The move takes the same query parameters as the list read on screen, so the
server judges it against the rows the caller sees. The body names the row and
exactly one neighbour:

```json
{ "id": "TODO-3", "before": "TODO-1" }
```

The server stores the order of the rows from the top through the moved row,
or through the lowest row placed before, whichever is lower. Rows below keep
the list sort. A placed row that a filter hides, or that leaves the list,
keeps its place but takes no slot while it is not shown. Each user holds at
most 500 placed rows per list; the lowest are dropped first. The route always
judges the move against the stored order, so `manual_order=1` is optional.

| Status | When |
|--------|------|
| 204 | The move was stored |
| 400 | Invalid JSON, no neighbour, both neighbours, or the row is its own neighbour |
| 403 | The caller has no user identity |
| 404 | The list is not manual, or the row or neighbour is not among the caller's rows |
| 413 | The body is larger than 4 KiB |

## Assign: GET/POST /api/v1/_assign

Applies a list or page `assign:` block. See "Moving items into
a list" in the data-entry guide for the configuration.

`GET ?list=ID` or `GET ?page=ID&target=ID` answers the resolved block. The SPA
uses it as a create form's prefill:

```json
{
  "entity_type": "todo",
  "properties": { "when": "today", "start_date": "2026-11-24" },
  "relations": { "in_project": { "data": [{ "type": "project", "id": "PRJ-1" }] } }
}
```

A relation that allows one outgoing edge comes as `data` (replace); any other
as `add`, the same wire shape as a PATCH `relations` field.

`POST {"list": ID, "entities": [ADDR, ...]}`, or with `"page"` and `"target"`
instead of `"list"`, writes the block to 1 to 100 entities. Each entity is
written through the entity PATCH handler, so it is authorized, validated and
audited as a PATCH. The answer is per entity:

```json
{ "results": [
  { "id": "TODO-1", "ok": true, "status": 200, "matches": true },
  { "id": "TODO-2", "ok": false, "status": 403, "code": "forbidden" }
] }
```

`matches` is set for a list only: whether the entity is in the list after the
write. A refused row leaves the others written.

| Status | When |
|--------|------|
| 400 | Neither or both of `list` and `page`; no `target` for a `target` relation; an empty or oversized `entities` |
| 404 `assign_not_found` | The list or page has no `assign:` (config is not secret, so the key is named) |
| 404 `not_found` | The `target` entity, or an entity id in the block, is not readable |
