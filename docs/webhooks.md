# Declarative webhook routes

Map an inbound HTTP request onto entity writes from `data-entry.yaml`, without
writing Lua. The common integration shapes — a monitoring alert, a form post, an
upstream event — are all the same small pipeline.

Declared under `webhooks:`; **the hook id is the URL segment**, so
`webhooks: { icinga-alert: ... }` serves `POST /hooks/icinga-alert`. There is no
`path:` key.

The same mapping vocabulary drives [feed subscriptions](feed-subscriptions.md),
which poll an RSS, Atom or JSON Feed instead of receiving a request.

**When this vocabulary is not enough**, a
[request-scoped action](data-entry.md#request-scoped-actions) is the escape
hatch: an odd payload shape, a response a third party needs in a specific form,
or logic that is not find/create/append. It is the same request in — a parsed
body, the query string, an allowlisted set of headers, under the same size cap —
but the mapping is Lua and the response is the script's to choose. Reach for it
when a hook here would need a `condition:` or a second pass; the declarative
route is the better answer whenever it fits.

## Producer authentication is NOT rela's job

**rela does not authenticate the sender.** There is no HMAC verifier, no shared
secret and no per-endpoint token, and none is planned. The fronting proxy
(oauth2-proxy or your ingress) terminates producer authentication and
hands rela an ACL-bounded request.

If you expose `/hooks/*` directly to the internet with no proxy, anyone who can
reach it can drive these pipelines. That is a deployment decision, not a gap to
work around in config.

## Three workflows

Uniqueness is a property of *your* schema, not something the webhook layer
assumes. Which workflow you get depends on which blocks you write:

| `find:` | `create_if_missing:` | Workflow |
|---------|----------------------|----------|
| absent  | present | **Always create** — every delivery makes a new entity |
| present | present | **Find-or-create** — look up, create when absent, then mutate |
| present | absent  | **Find and update only** — a miss is a no-op |

`find:` is optional, and a `match:` key is required only when
`create_if_missing:` is present. Without one, find-or-create could not identify
the entity the previous delivery created, so every alert would mint a duplicate.

### Always create

```yaml
webhooks:
  contact-form:
    create_if_missing:
      type: enquiry
      properties:
        title: "{{body.subject}}"
        email: "{{body.email}}"
    respond: { status: 202 }
```

### Find-or-create

```yaml
webhooks:
  icinga-alert:
    find:
      type: incident
      match: [host, service]
    create_if_missing:
      template: incident
      properties:
        title: "{{body.host}}/{{body.service}}"
        host: "{{body.host}}"
        service: "{{body.service}}"
        status: open
    then:
      - append_section:
          section: Notifications
          content: "- {{now}} **{{body.state}}** — {{body.output}}"
    respond: { status: 200 }
```

### Find and update only

```yaml
webhooks:
  resolve-incident:
    find:
      type: incident
      match: [host, service]
    then:
      - set:
          status: resolved
```

A delivery matching nothing answers `200` with `{"action":"no_match"}`. It is
not an error — nothing to update is a legitimate outcome.

### Types with faces

When `find.type` declares `faces:`, name the face the hook works on with
`find.face`. The hook matches entities at that face, edits that face, and
creates new entities at it. A delivery cannot name a face, so the face is part
of the configuration. Loading fails when a faced type has no `find.face`, when
the face is not declared, or when a faceless type has one. A
`create_if_missing.type` other than `find.type` must not declare faces.

```yaml
webhooks:
  policy-review:
    find:
      type: policy
      face: draft
      match: [reference]
    then:
      - set:
          review_status: requested
```

## Identity: a computed, unique property

You name the source fields; **rela derives the key**. Declare the key as a
`computed:` property on the entity, not as a hash in the webhook config:

```yaml
# schema.yaml
incident:
  properties:
    alert_key:
      type: string
      unique: true
      computed: sha256(entity.host .. "/" .. entity.service)
```

The key belongs to the entity, so *every* writer — webhook, Lua, CLI, sync —
derives the same identity. A webhook-local hash would leave the invariant
unenforced everywhere else.

Computed values are materialized on **write**, so `find:` matches on stored
values. The webhook therefore sets the SOURCE fields (`host`, `service`) and
rela derives the key — not the reverse.

### `sha256()` returns lowercase hex

`sha256(s)` in a `computed:` expression returns the **64-character lowercase hex**
digest. This encoding is effectively permanent: the value is stored, indexed and
usually `unique:`, so changing it would invalidate every key already persisted.
Hex matches `crypto.sha256_hex` in Lua and the content-hash key Icinga DB uses
for the same purpose.

## Concurrency: what is and is not guaranteed

The pipeline detects conflicts rather than locking, and retries a bounded number
of times (8 attempts, with a short random pause between them) before answering
`409`.

**Be precise about the guarantee you get, because it differs by tier:**

| Situation | Guarantee |
|---|---|
| Concurrent creates, `unique:` declared, **PostgreSQL** | Race-free. The derived unique index is atomic; the loser re-finds and updates. |
| Concurrent creates, `unique:` declared, fs / sqlite | Safe in practice — those tiers are single-writer — but the uniqueness check is a scan, not a constraint. |
| Concurrent creates, **no** `unique:` | Can duplicate under concurrent delivery. The vocabulary offers the safety; it does not mandate it. |
| Concurrent `append_section`, one or several rela processes | Safe. Each append is a compare-and-swap on the entity's stored version; a delivery that loses re-reads and retries. |

The append guarantee holds across processes that share one PostgreSQL database.
A
delivery answers `409` only when it loses the conflict retry budget, which
takes sustained contention on one entity.

## Producer support

Interpolation reaches top-level scalars and nested objects
(`{{body.commonLabels.severity}}`), but **not array elements** —
`{{body.alerts.0.labels.alertname}}` resolves to the empty string.

| Producer | Status |
| --- | --- |
| **Icinga 2** | Supported. You write the body yourself in a NotificationCommand, so emit a flat JSON object (or form-encode it). |
| **Prometheus Alertmanager** | Not yet. Every alert is inside `alerts[]`, and one POST may carry several. |
| **Grafana 9+ (unified alerting)** | Not yet. Alertmanager-compatible payload, same reason. |
| **Grafana <=8 (legacy)** | Not yet. `evalMatches[]`. |

Array indexing and per-element iteration are planned. Until then,
an array-shaped producer needs a small transform in front of rela (any tool that
flattens one alert per POST), or a Lua action.

Note that an unresolved reference is the empty string, not an error — so a
template pointing into an array creates entities with empty fields rather than
failing loudly. Check your first delivery landed as expected.

## Load shedding

At most 8 deliveries run at once, across all hooks. Beyond that a delivery is
refused with **503** and a `Retry-After` header rather than queued.

The bound exists because this endpoint is unauthenticated by rela (the proxy in
front owns that), so an unbounded flood would compete with every other writer,
including the UI. Shedding early is better than a slow success the producer has
already timed out on.

Producers should treat 503 as retryable and honor `Retry-After`. Icinga does
not retry at all, so pair it with a NotificationCommand that does
(`curl --retry`).

## Delivery loss is the sender's to solve

rela does not persist-then-process. A rela restart or outage mid-delivery loses
that delivery, and a producer that does not retry (Icinga executes a notification
command exactly once and never re-queues) will lose the alert whatever rela does.

Close this sender-side: a notification command is just a script, so have it POST
with retry (`curl --retry 5 --retry-connrefused`, or a wrapper). For guaranteed
capture, poll the producer's API/event stream rather than relying on push. This
matches rela's existing stance that mail is "notification, never a system of
record".

## Template vocabulary

| Reference | Resolves to |
|---|---|
| `{{body.<path>}}` | A field of the parsed body; dotted paths walk nested objects |
| `{{query.<name>}}` | A query-string parameter |
| `{{header.<name>}}` | An **allowlisted** request header (case-insensitive) |
| `{{now}}` | Delivery timestamp, RFC 3339 UTC |
| `{{today}}` | Delivery date, `YYYY-MM-DD` |

An unresolved reference becomes the **empty string**, not the literal text. A
stored `{{body.host}}` would be a silent corruption that looks like a template
bug forever; empty is visibly missing and cannot be mistaken for data.

### Body encodings

Bodies may be JSON (the default) or `application/x-www-form-urlencoded`. The
media type is read from `Content-Type`; parameters and case are ignored, so
`application/json; charset=utf-8` and `APPLICATION/JSON` both work. Anything
unrecognised — including a missing `Content-Type` — is parsed as JSON.

Two differences follow from a form body being a flat list of string pairs:

- **Nested paths do not resolve.** `{{body.alert.host}}` addresses nested JSON;
  a form has no nesting, so with a form body it resolves to the empty string.
  Send JSON if you need structure.
- **A repeated key keeps the FIRST value.** `tag=a&tag=b` yields `a`; `b` is
  dropped. One key addresses one value, and a flat body cannot represent both.

An empty body is valid — useful for a hook driven entirely by `{{query.*}}`.
An unparseable body of either kind is a `400` and writes nothing.

## Headers are an allowlist

Headers are exposed to templates only if you list them:

```yaml
webhooks:
  icinga-alert:
    headers: [X-Delivery-Id]
```

Anything not listed resolves to empty. This is deliberate: headers carry session
cookies, bearer tokens and proxy-injected identity assertions, and a template
that could reach any header would let a hook persist a credential into entity
content — where it is then served back on every read.

Credential-bearing and identity-asserting names (`Authorization`, `Cookie`,
`Proxy-Authorization`, the `X-Forwarded-*` / `X-Auth-Request-*` family,
`X-Remote-User`) are **refused at config load** whatever you write.

## Body size cap

Inbound bodies are capped at **1 MiB** by default; override per hook with
`max_body_bytes:` (ceiling 8 MiB). An oversized body is rejected with `413` and
writes nothing — it is never truncated, because a truncated form body parses
cleanly and would store a quietly-wrong entity.

## `append_section`

```yaml
then:
  - append_section:
      section: Notifications
      content: "- {{now}} {{body.state}}"
```

The content is appended after the last content line of the named section (before
the next heading of the same or higher level). Heading matching is
case-insensitive.

### Multi-line content is yours; multi-line values are not

`content:` may span several lines, so an entry can have structure:

```yaml
then:
  - append_section:
      section: Timeline
      content: |-
        #### {{now}} — {{body.host}}

        - state: {{body.state}}
        - output: `{{body.output}}`
```

Every **interpolated value** is flattened to one line first: `\n` and `\r` in
`{{body.output}}` become spaces. That is the boundary that matters — a producer
that could emit a newline could emit `## Heading`, which would become a SIBLING
of the section it was appended to, so every later delivery would land above it
and the document would silently reshape itself.

A value is not otherwise escaped: `**bold**` or a link in `{{body.note}}` renders
as markdown. The producer may send markdown on purpose. [Feed
subscriptions](feed-subscriptions.md) escape their text values instead.

### Sanitising

Any caller that may reach the hook chooses its values, so rela sanitises every
markdown body a hook fills: `create_if_missing.content` and each
`append_section` block. After interpolation, rela renders the body to HTML,
cleans it with an allowlist and converts it back to markdown. This removes:

- images, such as a tracking pixel in `![](https://t.example/p.gif)`;
- raw HTML, such as `<img>` or `<script>`. The text between inline tags such
  as `<b>` is kept; an HTML block, such as a `<script>` element, is removed
  whole;
- the target of a link whose scheme is not `http`, `https` or `mailto`, such as
  `javascript:` or `data:`. Relative links lose their target too. The link text
  is kept.

Headings, emphasis, lists, code, quotes, tables and `http`, `https` and
`mailto` links are kept. The markdown can change form: a line wrap inside a
paragraph becomes a space, and `*` lists may become `-` lists. Text that
literally reads `&lt;` or `&gt;` comes back as `<` or `>`. A code fence loses
its language, so a `mermaid` fence becomes a plain code block without a
diagram or syntax highlighting.

The check runs on the whole body, not on each value, because a value can sit
inside the template's own link syntax, as in `[report]({{body.url}})`. Your
template is sanitised too: an image or raw HTML you write in `content:` is
removed. Properties are not markdown and are not sanitised.

Sanitising works on blocks, the parts of the body between blank lines. Its
cost grows faster than the size of a block, so rela limits it:

- a body over 32 KiB is escaped whole, so it shows as literal text;
- a block is escaped on its own when it is over 4 KiB, when it cannot be
  converted, or when its converted form is more than twice its size;
- only the first 512 blocks are converted; the rest are escaped;
- a body may hold at most 4096 table cells. A block with a line that holds
  both `|` and `-` counts as its widest line's `|` count times its line
  count, even inside a quote or list; other blocks count zero. A block that would go over this
  limit is escaped.

A reference definition, such as `[1]: https://example.org`, only applies to a
link in the same block. A link that uses a definition from another block shows
as literal text.

### Markdown fields

A field whose value is a whole markdown document, such as a mail body converted
to markdown, is unreadable on one line. List it under `markdown:` to keep its
line breaks:

```yaml
webhooks:
  nieuws-mail:
    markdown: [body.body_text]
    create_if_missing:
      type: nieuwsbericht
      properties:
        title: "{{body.subject}}"
      content: "{{body.body_text}}"
```

A `markdown:` reference keeps its line breaks **only in
`create_if_missing.content`**. The entity is new there, so its headings cannot
forge a sibling of an existing section. NUL bytes are removed. Like every
webhook value, it is not escaped, but it is [sanitised](#sanitising) with the
rest of the body.

The load fails when a `markdown:` reference is used anywhere else: a
`create_if_missing:` property, `find.values`, a `find.match` key that reads the
body field of the same name, a `set:` value or `append_section` content.

The load also fails when markdown content is combined with an `append_section`
step. The new body's headings could forge the section the step appends to.

Each entry must be a `body.<path>` reference that some template uses. A listed
entry that no template uses fails the load, so a typo is caught. The value
must be a string; an object or array is written as one line of JSON.

The `append_section` check covers one hook only. If another hook, a feed, a
trigger or a script later appends a section to an entity this hook created,
it may land in a heading the producer wrote. Do not append to the type such a
hook creates unless you accept that.

Apart from [sanitising](#sanitising), the shape you write in `content:` is not
touched. It is your document; a heading
level that collides with the surrounding structure is yours to get wrong, the
same as any other line you put in a template.

Flattening happens during interpolation, so it applies to **every** `{{...}}` in
a hook — `set:` values, `find:` match values and `create_if_missing:` properties
as well as `content:`. A newline a producer sends never survives into a property
value or a match key either.

**A missing section is created**, as a new `## <section>` at the end of the body,
rather than erroring. For an alert pipeline an error would discard a delivery the
producer will never resend; an unplanned heading is visible and trivially edited.
It also means a freshly created entity accumulates notifications from the first
delivery without the template and the hook having to be kept in sync.

Steps must be **pure**: a conflict retry re-runs the whole `then:` list.

## Responses

| Status | Meaning |
|---|---|
| `200` (or your `respond.status`, any 2xx) | Delivered. Body: `{"hook","action","entity_id"}` where `action` is `created`, `updated` or `no_match` |
| `400` | Malformed body |
| `404` | No such hook |
| `409` | Lost the conflict retry budget — retrying is reasonable |
| `413` | Body over the cap |
| `500` | Pipeline failure (details in the server log, not the response) |
| `504` | Exceeded the 30s processing timeout |

Errors deliberately do not echo internals: a failure message can carry stored
property values, and the producer is not necessarily entitled to them.

## Validation is at load time

A malformed hook is a **load error**, not a runtime surprise — an unknown entity
type, a match on a property that does not exist, a step with two actions, a
non-2xx `respond.status`, a forbidden header. A webhook that silently misfires
loses data from a producer that does not retry, so failing the load is the safe
direction.

Routes are mounted per configured hook at startup, so **adding or removing a hook
needs a restart**. Changing an existing hook's behaviour (its find, steps or
response) is picked up on config reload.

## ACL

Reads go through the same ACL read path as every other read: gated on the stored
type, `visible:`-hidden fields redacted, and a denied entity reported as a plain
miss. A hook whose principal cannot see the matching entity will therefore
*create* a new one rather than silently updating an invisible row.

Writes go through `entitymanager`, so they are audited like any other write and
attributed to `system:webhook:<hook-id>`.

The `system:` prefix is deliberate. A hook is granted its write rights in
`acl.yaml`, so its principal is both grantable and privileged — exactly what
`principal.IsReserved` protects. Reserving it stops a caller asserting
`system:webhook:my-hook` through `-principal-header` on the ordinary API and
inheriting the hook's grants.

### Capping hooks with a client baseline

Every delivery has the principal type `webhook`. A client baseline that lists
`webhook` in `applies_to` therefore caps every hook in the project, on top of
the role each hook gets in `assignments:`:

```yaml
roles:
  icinga-webhook:
    read: [incident]
    create: [incident]
    update: [incident]

assignments:
  system:webhook:icinga-alert: icinga-webhook
  system:webhook:icinga-recovery: icinga-webhook

client_baselines:
  hooks:
    applies_to: [webhook]
    read: [incident]
    create: [incident]
    update: [incident]
    deny_delete: ["*"]
    deny_permissions: ["*"]
```

The baseline also removes grants from the `everyone` role and from asserted
roles, so a hook cannot pick up access that a later role change gives to every
user. Without a `webhook` baseline a hook has its role's full access, as
before. `rela acl audit` reports that case as `A15-webhook-uncapped`.

All hooks share one type. The baseline is the upper bound for the class of
hooks. To give one hook less access than another, give it its own role in
`assignments:`; each hook already has its own identity.

A delivery fails when its own write falls outside the ceiling, and nothing is
written. Keep `read` on the find type: when the hook cannot read the type, the
find never matches and every delivery creates a new entity.

The ceiling covers:

- the hook's own find, create and update;
- inline Lua automation actions fired by the hook's write. They run as the
  hook. When one is refused, the hook's write stands and the server log shows
  `ingest: automations failed after write`.

The ceiling does not cover:

- declarative automation actions (`set:`, `create_entity:`,
  `create_relation:`). These are system writes for every caller and no ACL
  checks them;
- `background: true` actions. They run as `run_as` or `system:automation`;
- Lua scripts with `allow_acl_bypass`;
- transition guards that need a permission the baseline denies. These fail
  closed, so a transition the hook triggers is refused.

### Checking a hook's access in CI

`rela acl map --webhook <id>` shows what a hook may do after the ceiling. You
do not name the principal type. The report lists each type and verb, the named
permissions held and the relation types the hook may write. It also checks
that the hook's mapping is possible: read on the find type, create on the
create type and update where the hook sets properties. It also reports a match
property that the client ceiling hides (`redact:`, or left out of `visible:`).
The find cannot compare a hidden field, so it never matches: a hook with
`create_if_missing` creates a new entity on every delivery, and a hook without
it never updates anything.

`--expect <file>` compares the access with a file and prints the differences:

```yaml
# ci/acl/icinga-alert.yaml
types:
  incident: [read, create, update]
permissions: []
relations:
  affects:
    create: [incident]
    update: [incident]
```

```console
$ rela acl map --webhook icinga-alert --expect ci/acl/icinga-alert.yaml
Effective access for webhook icinga-alert (system:webhook:icinga-alert) — verbs: read, create, update, delete
  as client type "webhook" — client baseline "hooks" is applied below.
      incident
          create (all incident): role icinga-webhook [global]
          read (all incident): role icinga-webhook [global]
          update (all incident): role icinga-webhook [global]
  permissions: none
  relation writes:
      affects: create from incident; update from incident
  webhook mapping needs:
      read incident: held
      create incident: held
Expectations ci/acl/icinga-alert.yaml: access matches.
```

If the file listed only `incident: [read, create]` and no relations, the last
lines would show the drift and the command would exit with code 1:

```console
Expectations ci/acl/icinga-alert.yaml: 3 difference(s). + held but not expected, - expected but not held.
  + types.incident: update (role icinga-webhook [global])
  + relations.affects: create from incident
  + relations.affects: update from incident
```

The file format:

- `types` maps a type to its verbs: `read`, `create`, `update`, `delete`.
  `verb:some` means the verb is held on some entities only. `type@face` names
  one face of a faced type.
- `permissions` lists named permissions.
- `relations` maps a relation type to `create`, `update` or `delete`, each
  with the source types it may be written from.
  `update:some` means from some entities of that type only, because a `when:`
  decides which.
- A section you leave out expects nothing.

The comparison does not cover:

- `rename` grants;
- field-level access (`visible:`, `redact:`);
- face grants from a role held on one entity only;
- relation writes from one face of a source type, for a relation with
  `scope: content`.

Check those in the policy file.

Exit codes:

| Code | Meaning |
| ---- | ------- |
| 0 | The access matches the file and the mapping check passes. |
| 1 | The access differs from the file, the mapping check fails (also without `--expect`), or the command failed (for example an unknown hook id or an invalid file). |

`--expect` also works with `--principal`, for any user or service identity.
Add `rela acl audit --fail-on=medium` to the same CI job so a removed baseline
fails the build.
