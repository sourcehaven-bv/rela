---
audience: intermediate
id: GUIDE-hooks
order: 11
status: published
summary: Run code when something happens, with one tested recipe per event
title: Hooks
type: guide
---

This page answers one question: how do I run code when something happens?
rela has no single hooks file. Each kind of event has its own feature, in the
file where that event lives. The table below maps each event to its feature.
The recipes after it are complete and can be copied into a project.

## Which feature handles which event

| When this happens | Use | Configured in |
| ----------------- | --- | ------------- |
| An entity is created or updated | A trigger with `created: true` or `updated: true` | `flows.yaml`, see [Triggers](flows.md#triggers) |
| A property changes to a value | A trigger with `property:` and `becomes:` | `flows.yaml`, see [Trigger events](flows.md#trigger-events) |
| An entity is deleted | A trigger with `deleted: true` and a background script | `flows.yaml`, see [Running a script when an entity is deleted](flows.md#running-a-script-when-an-entity-is-deleted) |
| A relation is added or removed | A trigger with `relation_created:` or `relation_removed:` | `flows.yaml`, see [Triggers on a relation](flows.md#triggers-on-a-relation) |
| A value must be cleaned up before the save, or the save refused with a message | A before-save hook | `flows.yaml` `hooks:`, see [Before-save hooks](flows.md#before-save-hooks) |
| A write must be refused | A validation rule with `enforce: write` | `schema.yaml`, see [Enforcing a rule on write](schema.md#enforcing-a-rule-on-write-enforce-write) |
| A value must follow from other values | A `computed:` property | `schema.yaml`, see [Computed properties](schema.md#computed-properties) |
| A user clicks a button | An action, on a detail page or a list toolbar | `data-entry.yaml` and `actions/`, see [Actions](data-entry.md#actions) |
| A time of day or an interval comes round | A scheduled task | `schedules.yaml`, see [Scheduled tasks](scheduled-tasks.md) |
| An outside system calls rela | A webhook route, or a request-scoped action | `data-entry.yaml`, see [Webhooks](webhooks.md) and [Request-scoped actions](data-entry.md#request-scoped-actions) |
| A change must reach an outside system | A trigger with a background script and the `http` capability | `flows.yaml`, see [Background scripts](flows.md#background-scripts) |
| A change must reach a person by mail | A script with the `mail` capability | `.rela/mail.yaml`, see [Outbound mail](mail.md) |

A background script runs on the job queue of `rela-server` and the desktop
app, so a save does not wait for it. Other commands, such as `rela update`,
run it right after the save. There the save waits for the script, and a
failed script is not retried. Use a background script for anything that talks
to an outside system.

A background script runs as `system:automation`, or as its `run_as`
identity, not as the user who saved. With an `acl.yaml`, give that identity a
role that can read what the script reads. Without one, the job cannot read the
entity and ends with a warning in the log.

A before-save hook is the one piece of Lua that runs before a save. It can
change the proposed values or refuse the save, but it cannot read other
entities or reach outside systems. A trigger's `set` output, a computed
property and a validation rule with `enforce: write` need no Lua at all.

## Recipes

Each recipe was run in a scratch project with this schema. Change the names to
match your own.

```yaml
# schema.yaml
version: "1.0"

types:
  ticket_status:
    values: [open, in-progress, done, archived]
    default: open

entities:
  person:
    label: Person
    id_prefix: "PER-"
    id_type: short
    properties:
      name: { type: string, required: true }
      email: { type: string }

  ticket:
    label: Ticket
    id_prefix: "TKT-"
    id_type: short
    properties:
      title: { type: string, required: true }
      status: { type: ticket_status, required: true }
      resolution: { type: string }
      closed_on: { type: date }
      blocked: { type: boolean }

  checklist:
    label: Checklist
    id_prefix: "CHK-"
    id_type: short
    properties:
      title: { type: string, required: true }

relations:
  owned-by: { from: [ticket], to: [person] }
  has-checklist: { from: [ticket], to: [checklist] }
  blocked-by: { from: [ticket], to: [ticket], inverse: blocks }
```

Run `rela validate` after each change. It checks `schema.yaml`, `flows.yaml`,
`data-entry.yaml` and `schedules.yaml`, and names the rule that is wrong.

### Send a mail when the status changes

Mail the ticket's owner when the ticket is done. The script runs in the
background, so a slow mail server never holds up the save.

```yaml
# flows.yaml
triggers:
  mail-owner-on-done:
    description: Mail the ticket's owner when the ticket is done
    on: { entity: ticket, property: status, becomes: done }
    outputs:
      - script:
          file: mail-owner.lua
          background: true
          capabilities: { mail: true }
```

```lua
-- scripts/mail-owner.lua
for _, rel in ipairs(rela.get_relations({ from = entity.id, type = "owned-by" })) do
  local owner = rela.get_entity(rel.to)
  if owner and owner.properties.email then
    local ok, err = mail.send{
      to = owner.properties.email,
      subject = entity.id .. " is done",
      text = entity.properties.title .. " was closed: " .. (entity.properties.resolution or ""),
    }
    if not ok then error(err.kind .. ": " .. err.message) end
  end
end
```

Mail also needs `.rela/mail.yaml` with a transport and a `recipients:` block.
Without `recipients:`, every address is refused. See
[Outbound mail](mail.md#who-may-receive-mail).

```yaml
# .rela/mail.yaml
transport: smtp
host: smtp.example.com
from: rela@example.com
recipients:
  also_allow:
    - "*@example.com"
```

`mail.send` puts the message in an outbox, and the outbox retries delivery
on its own. An error from `mail.send` means the message was refused, for
example because the address is not allowed. The script raises it, so the job
is marked as failed and the error is logged.

### Compute a property

Give each ticket a risk score from two numbers. rela writes a computed
property on every create and update. It cannot be edited by hand. When you
change the expression later, existing rows keep their old value until a
`recompute_computed` migration runs. See
[Computed properties](schema.md#computed-properties).

```yaml
# schema.yaml, under entities.ticket.properties
impact: { type: integer }
likelihood: { type: integer }
score:
  type: integer
  computed: entity.impact * entity.likelihood
```

A ticket with `impact=3` and `likelihood=4` stores `score: 12`. The expression
reads only the entity itself. To store a value that depends on the change,
such as the date a ticket was closed, use a trigger's `set` output:

```yaml
# flows.yaml
triggers:
  stamp-closed-on:
    on: { entity: ticket, property: status, becomes: done }
    outputs:
      - set: { properties: { closed_on: "{{today}}" } }
```

The `set` values are part of the same write and the same audit record.

### Refuse a write

Refuse to mark a ticket done when it has no resolution.

```yaml
# schema.yaml
validations:
  - name: done-needs-resolution
    description: A ticket that is done says how it was resolved.
    entity_type: ticket
    enforce: write
    when: ["status=done"]
    then: ["resolution!="]
```

```text
$ rela update TKT-UJDU -P status=done
validation errors:
  validation rule "done-needs-resolution" is not satisfied: A ticket that is done says how it was resolved.
```

The API answers `422 validation_failed`. Setting `status` and `resolution` in
one write is accepted. Without `enforce: write`, the rule only reports in
`rela analyze validations`.

### Call an outside HTTP endpoint

Send each new or changed ticket to another system.

```yaml
# flows.yaml
triggers:
  tell-tracker:
    on: { entity: ticket, created: true, updated: true }
    outputs:
      - script:
          file: tracker-push.lua
          background: true
          capabilities: { http: true }
```

```lua
-- scripts/tracker-push.lua
local resp, err = http.post(
  "https://tracker.example.com/tickets",
  rela.json.encode({ id = entity.id, title = entity.properties.title, status = entity.properties.status }),
  { headers = { ["Content-Type"] = "application/json" }, timeout = 10 }
)
if not resp then error("tracker unreachable: " .. err.message) end
if resp.status_code >= 300 then error("tracker said " .. resp.status) end
```

A job can run more than once, so the receiving side should accept the same
ticket twice. Saves made while a job waits are merged into one run. The job
reads the ticket again when it runs, so `entity` is the current state and
`old_entity` is nil. To send a
token, add `secrets: [tracker_token]` to `capabilities` and read it as
`rela.secrets.tracker_token`. See [Background scripts](flows.md#background-scripts)
for `run_as` and `retry`.

### Clean up every night

Archive tickets that were closed more than 30 days ago.

```yaml
# schedules.yaml
tasks:
  - name: archive-old-tickets
    script: archive-old-tickets.lua
    every: day
```

```lua
-- scripts/archive-old-tickets.lua
local archived = 0
for _, t in ipairs(rela.list_entities("ticket", "status=done")) do
  local closed = t.properties.closed_on
  if closed and rela.days_since(closed) > 30 then
    rela.update_entity(t.id, { status = "archived" })
    archived = archived + 1
  end
end
print("archived " .. archived .. " tickets")
```

Start the scheduler with `rela scheduler`. `rela-server` also runs it. A task
that has never run starts at once, so you see the result on the first start.
Renaming a task also makes it run at once.
With an `acl.yaml`, give the scheduler's identity a role first. See
[Identity and what a task can read](scheduled-tasks.md#identity-and-what-a-task-can-read-run_as).
`list_entities` returns at most 2000 rows per call.

### Add a custom button

Show a Reopen button on a ticket that is done or archived.

```yaml
# data-entry.yaml
actions:
  reopen-ticket:
    label: "Reopen"
    script: reopen.lua
    available_on:
      entity_types: [ticket]
    when: "entity.status == 'done' or entity.status == 'archived'"
    confirm: "Reopen this ticket?"
```

```lua
-- actions/reopen.lua
rela.update_entity(entity.id, { status = "open" })
return { message = entity.id .. " is open again", message_type = "success" }
```

Unlike a background trigger script, an action script runs as the user who
clicked, so their access rules apply. The
server checks `when` again when the button is pressed: on an open ticket the
action is refused with `action_not_available`. Add `permission:` to limit who
may press it. For a button above a list, see
[Buttons on a list](data-entry.md#buttons-on-a-list-toolbar_actions).

### Create a linked entity

Create a checklist when a ticket moves to in-progress, and link it to the
ticket.

```yaml
# flows.yaml
triggers:
  ticket-checklist:
    on: { entity: ticket, property: status, becomes: in-progress }
    outputs:
      - create:
          type: checklist
          properties: { title: "Checklist: {{new.title}}" }
          relate: { type: has-checklist, from: subject }
          if_exists: skip
```

`if_exists: skip` creates no second checklist when the ticket moves back to
in-progress later. A property trigger fires on a change, not on a create, so
a ticket created as in-progress gets no checklist.

### React to a relation being added

Mark a ticket as blocked when it gets a `blocked-by` relation, and clear the
mark when the last one is removed.

```yaml
# flows.yaml
triggers:
  mark-blocked:
    on: { entity: ticket, relation_created: blocked-by }
    outputs:
      - set: { properties: { blocked: "true" } }

  mark-unblocked:
    on:
      entity: ticket
      relation_removed: blocked-by
      when: "not related(entity, 'blocked-by', {})"
    outputs:
      - set: { properties: { blocked: "false" } }
```

The rule fires for the relation's source, the ticket that is blocked. The
`set` is part of the relation write, so the writer needs permission to update
that ticket. Deleting or renaming a ticket does not fire these rules.

### Clean up an e-mail address before the save

Lower-case the address and strip spaces, on every create and update.

```yaml
# flows.yaml
hooks:
  person:
    script: scripts/hooks/person.lua
```

```lua
-- scripts/hooks/person.lua
if entity.email then
  entity.email = string.lower(re.replace(entity.email, "\\s+", ""))
end
```

### Build a slug from a title

Fill in `slug` from the title when the ticket has none. Add
`slug: { type: string }` to `ticket` in the schema first.

```yaml
# flows.yaml
hooks:
  ticket:
    script: scripts/hooks/ticket.lua
```

```lua
-- scripts/hooks/ticket.lua
if entity.slug == nil and entity.title then
  local slug = re.replace(string.lower(entity.title), "[^a-z0-9]+", "-")
  entity.slug = re.replace(slug, "^-|-$", "")
end
```

### Refuse a save with a message

Refuse to close a ticket without a resolution. The caller gets a 422 with the
message. A type has one hook, so put this in the same file as the slug
recipe when you use both.

```lua
-- scripts/hooks/ticket.lua
if entity.status == "done" and (entity.resolution or "") == "" then
  error("a done ticket needs a resolution")
end
```

### Keep hidden values hidden

A hook sees every value of the entity, including properties that a
`visible:` rule in `acl.yaml` hides from some readers. rela does not check
where a hook writes them. A hook that copies a hidden value into a property
those readers can see discloses it to them. Only write a hidden value into a
property with the same `visible:` rule.

## Where to go next

- [Flows](flows.md#triggers) lists every trigger key, output and placeholder.
- [Lua scripting](lua-scripting.md) lists every function a script can call,
  and the capabilities that unlock HTTP, mail, AI and secrets.
- [Testing](testing.md) shows how to prove a trigger works with `rela test`.
