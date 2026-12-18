---
id: GUIDE-testing
type: guide
title: Testing and documenting your project
status: published
order: 34
audience: intermediate
summary: "Check a rela project in CI: analyze the data, validate the config and flows, run Lua tests on in-memory worlds, and build manuals whose assertions fail when the docs no longer match the app"
---

This guide is for developers who build an app on rela. It shows how to
check the project in CI, and how to generate documentation that stays
true.

rela gives you four kinds of check:

| Command | What it checks |
| --- | --- |
| `rela validate` | The config files: `schema.yaml`, `app.yaml`, `flows.yaml` and the rest |
| `rela flow validate` | `flows.yaml` against the schema and `acl.yaml` |
| `rela analyze` | The data: entities and relations against the schema |
| `rela test` | Your own test cases, in Lua, on in-memory copies of the app |

A fifth tool, `rela-docs`, builds manuals. A manual can assert claims
about the app, so a stale manual fails the build too.

The examples use the record collection from
`tutorials/record-collection/project`. It has artists, releases and
copies. The role `collector` may change everything. The role `guest` may
only read.

## Check the config

`rela validate` loads every config file and reports what is wrong. It
exits with code 1 when a file is invalid.

```text
$ rela validate
Validating schema...
  ✓ schema is valid
Validating app.yaml...
  ✗ data-entry config validation errors:
  - form "edit_copy": unknown entity type "cassette"
  - list "shelf": unknown entity type "cassette"
Validating flows.yaml...
  ✓ flows.yaml is valid
  ...
Validation failed.
```

## Check flows and triggers

`rela flow validate` checks `flows.yaml` against the schema, `acl.yaml`
and the schema's transitions. See [Flows](flows.md#checking-the-file).
It exits with code 1 on an error, and with code 0 when the project has no
`flows.yaml`.

This trigger clears the shelf of a copy when it is sold:

```yaml
triggers:
  sold-copy-leaves-shelf:
    description: Clear the shelf when a copy is sold
    on:
      entity: [copy]
      property: status
      becomes: sold
    outputs:
      - set: { properties: { shelf: "" } }
```

```text
$ rela flow validate
✓ flows.yaml is valid: 0 flow(s), 1 trigger(s).
```

A mistake names the trigger and the line:

```text
$ rela flow validate
flows.yaml: triggers:
  trigger "sold-copy-leaves-shelf": outputs[0]: line 10: field shelf not found in type triggers.rawSet
```

Here the output said `set: { shelf: "" }`. A `set` output needs the
values under `properties:`.

## Check the data

`rela analyze` checks the entities and relations on disk. rela accepts
data that is not yet valid, so that people and tools can edit the
markdown files freely. `analyze` is how you find what is wrong.

Three checks matter most in CI:

| Command | Finds |
| --- | --- |
| `rela analyze cardinality` | Relations below `min_outgoing` or above `max_outgoing` |
| `rela analyze properties` | Property values that do not match their type, such as an unknown enum value |
| `rela analyze validations` | Entities that break a rule in the schema's `validations:` |

`rela analyze all` runs these and the advisory checks: orphans,
duplicate titles, unique constraints, ID gaps and content states.

On a clean project:

```text
$ rela analyze cardinality
Coverage: per face for outgoing content-scoped bounds, otherwise families
✓ All cardinality constraints satisfied
$ rela analyze properties
Coverage: every face (each row checked on its own)
✓ All entity and relation properties are valid
$ rela analyze validations
✓ All 1 validation rules passed
```

Now add a release with format `double`, which the schema does not allow.
It has no artist. Also add an owned copy with no condition grade and no
release:

```text
$ rela analyze cardinality
Coverage: per face for outgoing content-scoped bounds, otherwise families
⚠ REL-002 must have at least 1 'by' relation(s), has 0
⚠ COPY-002 must have at least 1 'copy-of' relation(s), has 0
⚠ Found 2 cardinality violations
$ rela analyze properties
Coverage: every face (each row checked on its own)
✗ Found 1 property errors:

Entities (1):
  REL-002 (release):
    - Invalid value (allowed: [lp ep single box-set])
$ rela analyze validations
✗ A copy you own needs a condition grade (1):
  COPY-002: Bitches Brew, reissue
✗ Found 1 errors, 0 warnings across 1 rules
```

The last result depends on the rule's `severity`. With
`severity: warning` the rule reports `⚠` instead of `✗`.

### Exit codes

The exit code does not reflect every finding. Check it before you rely on
it in CI.

| Command | Exits with 1 when |
| --- | --- |
| `analyze validations` | A rule with `severity: error` fails, a rule cannot load or run, or a rule cannot read a row, such as an encrypted file |
| `analyze all` | The same as `analyze validations`; with `--prose` also when a checker fails |
| `analyze cardinality` | Never for a finding; only when the check itself fails |
| `analyze properties` | Never for a finding; only when the check itself fails |

A failed warning rule, a cardinality violation and an invalid property
value all exit with code 0. The exit code is the same with `-o json`.

`analyze validations` and `analyze properties` exit with 2 when an entity
file cannot be parsed, because the checks did not see all data.
`analyze validations` does this only when the schema has validation rules.
Both skip a relation file that cannot be parsed and exit with 0.
`analyze all` exits with 2 for an entity file and for a relation file.
With `-o json`, `properties` and `validations` can still report a `status`
of `success`, so only the exit code shows the unread file.

To gate CI on every finding, ask for JSON with `-o json`. Each check
reports a `status` of `success`, `warning` or `error`:

```text
$ rela analyze properties -o json
{
  "status": "error",
  "message": "Found 1 property errors across 1 entities and 0 relations",
  "coverage": "every face (each row checked on its own)",
  "count": 1,
  ...
}
$ rela analyze all -o json | jq -c '{status, message, count}'
{"status":"error","message":"Found 5 issues requiring attention","count":6}
```

Fail the job when the status is not `success` or `rela` exits with a code
other than 0. `set -o pipefail` makes the pipeline return the exit code of
`rela` rather than that of `jq`:

```bash
set -o pipefail
for check in cardinality properties validations; do
  status=$(rela analyze "$check" -o json | jq -r .status) || status="$status, exit $?"
  echo "$check: $status"
  [ "$status" = success ] || exit 1
done
```

Use the three checks rather than `analyze all` in CI if your project has
orphans or ID gaps that you accept.

`rela` writes log lines to stderr, so they do not mix with the JSON on
stdout.

## Write tests

`rela test` runs the Lua test files in the project's `tests/` folder. A
test file ends in `.test.lua`. Each case runs on a fresh in-memory copy
of the app. The copy uses your real `schema.yaml`, `acl.yaml`,
`flows.yaml` and scripts. It starts with no data, and nothing is written
to disk.

A case acts as a user from `acl.yaml`. Writes go through the same path as
in the app, so ACL rules, triggers and automations run.

### A test file

`tests/collection.test.lua`:

```lua
local t = require("rela.test")

local function release(a)
  local artist = a:create("artist", {id = "miles-davis", name = "Miles Davis"})
  local rel = a:create("release", {title = "Kind of Blue", year = 1959})
  a:link(rel, "by", artist)
  return rel
end

t.case("sold-copy-leaves-shelf: selling a copy clears its shelf", function()
  local me = t.as("me@example.com")
  local rel = release(me)
  local copy = me:create("copy", {title = "Kind of Blue", status = "owned",
    condition = "VG+", shelf = "A3"})
  me:link(copy, "copy-of", rel)
  me:update(copy, {status = "sold"})
  t.expect(me:get(copy.id).properties.shelf).to_be("")
end)

t.case("a guest cannot add a release", function()
  local guest = t.as("friend@example.com")
  t.expect_denied(function()
    guest:create("release", {title = "Bitches Brew"})
  end)
end)

t.case("a copy cannot be by an artist", function()
  local me = t.as("me@example.com")
  local artist = me:create("artist", {id = "miles-davis", name = "Miles Davis"})
  local copy = me:create("copy", {title = "Kind of Blue", status = "owned"})
  t.expect_error(function()
    me:link(copy, "by", artist)
  end, "not allowed")
end)
```

```text
$ rela test
ok      tests/collection.test.lua: sold-copy-leaves-shelf: selling a copy clears its shelf (44ms)
ok      tests/collection.test.lua: a guest cannot add a release (62ms)
ok      tests/collection.test.lua: a copy cannot be by an artist (57ms)
3 passed, 0 failed (seed 2373324913971281)
```

A failed case names the file and line:

```text
not ok  tests/collection.test.lua: sold-copy-leaves-shelf: selling a copy clears its shelf
        tests/collection.test.lua:17: expected nil, got ""
1 passed, 2 failed (seed 4981989101483622)
```

`rela test` exits with code 1 when a case fails.

The first case's name starts with the trigger's name. That is a useful
habit: a reader can see which trigger each case covers. rela's own
`tickets/tests/` follows it, and a Go test in the rela repository checks
that every trigger in `tickets/flows.yaml` has such a case. `rela test`
does not check this for your project.

### Flags

| Flag | Effect |
| --- | --- |
| `<paths>` | Test files or folders to run. The default is `tests/` |
| `--run=REGEX` | Run only the cases whose name matches |
| `--seed=N` | Use this seed for generated values and the clock. Each run prints its seed |
| `--require-tests` | Fail when no test file is found |
| `-o json` | Report as JSON |

Without `--require-tests`, a project with no tests passes:

```text
$ rela test
No test files found (looked in tests/)
$ rela test --require-tests
no test files found in tests/
```

Use `--require-tests` in CI, so that a moved folder does not turn the
step green.

### The test module

`local t = require("rela.test")` gives the test module. Test files run
in the script sandbox: there is no `io`, `os`, `debug` or `load`.

Cases and setup:

| Function | Does |
| --- | --- |
| `t.case(name, fn)` | Declare a case. Only at the top level of a file |
| `t.as(user)` | An actor for a user, with the roles `acl.yaml` gives it |
| `t.principal{name=, roles=}` | Declare a test principal with roles from `acl.yaml`, and return its actor |
| `t.fixtures(dir, ...)` | Load the entity and relation files under each folder as the starting data |

Call `t.principal` and `t.fixtures` before the case's first read or
write.

An actor has these methods. Call them with a colon, as in `me:create(...)`:

| Method | Does |
| --- | --- |
| `create(type, props, opts)` | Create an entity |
| `update(ref, props, opts)` | Change properties |
| `transition(ref, value, prop)` | Move a state-machine property |
| `delete(ref, opts)` | Delete an entity |
| `link(from, type, to, props)` / `unlink(from, type, to)` | Add or remove a relation |
| `get(ref)` / `list(type)` | Read as this actor |
| `related(ref, type)` | The targets of the outgoing relations of a type that the actor may read |
| `start_flow(name, ref)` | Start a flow on an entity |

A `ref` is an id, an `ID@face` address or an entity table. A failed write
raises an error.

Assertions. The first failed assertion ends the case:

| Assertion | Passes when |
| --- | --- |
| `t.expect(v).to_be(x)` | `v` equals `x` |
| `t.expect(v).to_equal(x)` | `v` equals `x`, compared deeply |
| `t.expect(v).to_contain(x)` | `v` contains `x` |
| `t.expect(v).to_be_nil()` / `not_to_be_nil()` | `v` is, or is not, nil |
| `t.expect_error(fn, pattern)` | `fn` raises an error that contains `pattern` |
| `t.expect_denied(fn)` | The ACL refuses `fn` |
| `t.expect_mail{to=, subject=, contains=}` | A mail with these parts was sent |
| `t.expect_access(user, table)` | The user's access is exactly the table, in the format of `rela acl map --expect` |
| `t.fail(msg)` | Never |

Time, data and outside services:

- **Clock.** `t.clock(iso)`, `t.advance(seconds)`, `t.now()`,
  `t.today()`, and `t.days(n)`, `t.hours(n)`, `t.minutes(n)`,
  `t.seconds(n)` for durations.
- **Generated values.** `t.random(...)`, and `t.fake.name()`, `email()`,
  `sentence()`, `word()`, `date{within=days}`, `pick(list)`,
  `value(type, prop)` and `entity(type)`. They come from the run's seed,
  so `--seed` repeats them.
- **Mail.** `t.mail()` returns the mail the case sent.
- **HTTP.** No call reaches the network. Each outbound call from a
  script or a webhook must match a stub from `t.http.stub{...}`, or the
  case fails. `t.http.calls()` lists the calls.
- **Secrets.** `t.secrets{name = value}` gives the case fake secrets. A
  case never reads `.rela/secrets.yaml`.
- **Flows.** Flow jobs wait until `t.flows.work()` runs them.
  `t.flows.run(id)` returns a run's state.

The full reference is the godoc of `internal/apptest` in the rela
repository.

## Document the project

`rela-docs build` turns a hand-written Markdown manual into a finished
one. The manual holds Lua islands: fenced blocks marked `rela`. The
islands generate reference tables and diagrams from the schema and
`acl.yaml`. Others assert claims, and the build fails when a claim no
longer holds. [Generated documentation](rela-docs.md) is the full
reference.

### Generated tables and diagrams

````markdown
# The record collection

`rela description()`

## Copies

Each copy records these fields:

```rela
typeref{ type = "copy", fields = "all" }
```

The condition grades mean:

```rela
values{ type = "copy", field = "condition" }
```

## Who may change the catalogue

```rela
roles_matrix{ type = "release" }
```
````

```text
$ rela-docs build manual/collection.md
# The record collection

A catalogue of a vinyl record collection: artists, labels, releases and the copies on your shelf.

## Copies

Each copy records these fields:

| Field | Type | Required |
|---|---|---|
| `title` | string | yes |
| `status` | copy_status |  |
| `condition` | grade |  |
| `paid` | decimal |  |
| `shelf` | string |  |

The condition grades mean:

| Value | Meaning |
|---|---|
| `M` | Mint, never played |
| `NM` | Near mint |
| `VG+` | Very good plus, light signs of play |
...

## Who may change the catalogue

| Type | Verb | collector | guest |
|---|---|---|---|
| `release` | create | ✓ |  |
| `release` | read | ✓ | ✓ |
| `release` | update | ✓ |  |
| `release` | delete | ✓ |  |
```

Other generators draw a relation graph (`graph{}`), a state diagram
(`lifecycle{}`) or a list of relations (`relations{}`). Their output is
Markdown and mermaid.

### Assertions

An assertion checks a claim the prose makes. It needs example data, so
the manual creates it with `create` and `link`. The data lives in memory
for the build only.

| Assertion | Claims |
| --- | --- |
| `shows{type, contains \| absent \| exactly}` | Which entities of a type exist |
| `refuses{who, op, type}` / `permits{...}` | That the ACL refuses, or allows, an action |
| `api{path, as, status, error, has, absent}` | What a real API request answers |
| `page{view, region, has, absent, ...}` | What the rendered web page shows |

````markdown
```rela
local a = create("artist", { id = "miles-davis", name = "Miles Davis" })
local r = create("release", { title = "Kind of Blue", year = 1959 })
link(r, "by", a)
shows{ type = "release", exactly = { r.id } }
refuses{ who = "friend@example.com", op = "update", type = "release" }
permits{ who = "me@example.com", op = "update", type = "release" }
```

A guest may browse the catalogue but not change it.
````

A passing assertion adds a short note to the output. Pass `emit = false`
to leave it out.

```text
> **✓ Verified** — `friend@example.com` (role `guest`) is **refused** `update` a `release`.
>
> Decided by `role-grant/-`.

> **✓ Verified** — `me@example.com` (role `collector`) **may** `update` a `release`.
```

Now give `guest` the right to update releases in `acl.yaml`. The prose
is now wrong, and the build says so with exit code 1:

```text
$ rela-docs build manual/collection.md
manual:30: resolve: refuses{who="friend@example.com", op="update", type="release"} failed
  claimed: refused
  actual:  PERMITTED
  rule:    role-grant/guest
```

`api{}` sends a real request to a temporary copy of the project, seeded
with the manual's data. `as` names a role from `acl.yaml`:

````markdown
```rela
create("release", { id = "REL-001", title = "Kind of Blue", year = 1959 })
api{ path = "/api/v1/releases/REL-001", as = "guest", status = 200, has = { "Kind of Blue" } }
api{ path = "/api/v1/releases/NOPE", as = "guest", error = "https://rela.dev/errors/not_found" }
```
````

```text
> **✓ Verified** — GET `/api/v1/releases/REL-001` as `guest` answers **200 OK**.
>
> The response names `Kind of Blue`.

> **✓ Verified** — GET `/api/v1/releases/NOPE` as `guest` answers **404 Not Found**.
>
> Error code `https://rela.dev/errors/not_found`.
```

`page{}` opens a screen of the web app in a headless browser and checks
its text. It runs in `rela-deck-docs`, not in `rela-docs`. `has` and `absent` need a `region` that says which part of the
page they are about, such as `list`, `menu`, `main` or `kanban-card`.
This checks the `shelf` list from `app.yaml`:

````markdown
```rela
local r = create("release", { id = "REL-001", title = "Kind of Blue", year = 1959 })
local c = create("copy", { title = "Kind of Blue, first press", status = "owned", condition = "VG+" })
link(c, "copy-of", r)
create("copy", { title = "Bitches Brew", status = "sold" })
page{ view = "list", list = "shelf", as = "guest", region = "list",
      has = { "Kind of Blue, first press" }, absent = { "Bitches Brew" } }
```
````

```text
> **✓ Verified** — On the `list` screen, the screenshot above was checked, not just captured.
>
> Confirmed NOT on the screen: Bitches Brew.
```

The views are `analyze`, `calendar`, `create`, `dashboard`, `entity`,
`form`, `history`, `kanban`, `list` and `search`.

An assertion that claims nothing is an error. `shows{type = "release"}`
alone fails the build, because it would pass whatever the data is.

### Screenshots

`screenshot{}` captures a screen of the web app for a seeded entity. Like
`page{}`, it runs in `rela-deck-docs`. It can draw arrows to fields and crop
to them. The image is written next to
the output file:

````markdown
```rela
local c = create("copy", { id = "COPY-001", title = "Kind of Blue, first press",
                           status = "owned", condition = "VG+" })
screenshot{
  view = "form", type = "copy", entity = c.id,
  arrows = { { at = "condition", text = "the grade of the vinyl" } },
  clip = "focus",
  out = "copy-form.png", alt = "The copy edit form",
}
```
````

```text
$ rela-deck-docs build manual/shot.md --out out/shot.md
$ ls out
copy-form.png  shot.md
```

### What each island needs

| Island | Needs |
| --- | --- |
| Tables, diagrams, `shows`, `refuses`, `permits`, `api` | Only `rela-docs` |
| `page`, `screenshot` | Chrome or Chromium, and `rela-deck-docs` from the [rela-deck](https://github.com/sourcehaven-bv/rela-deck) repository |

A manual without `page{}` or `screenshot{}` never starts a browser.
`rela-docs` fails those islands with a clear error. In `rela-deck-docs`, they
fail the build when the browser is missing.
They never write a placeholder.

Use `--strict` to also fail when an island produces nothing.

## Run the checks in CI

This GitHub Actions job runs every check. It installs `rela` and
`rela-docs` with `go install`. The manual here has no `page{}` or
`screenshot{}`, so it needs no browser.

```yaml
name: rela checks

on:
  pull_request:
  push:
    branches: [main]

jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version: stable

      - name: Install rela
        run: |
          go install github.com/Sourcehaven-BV/rela/cmd/rela@latest
          go install github.com/Sourcehaven-BV/rela/cmd/rela-docs@latest

      - name: Validate config
        run: rela validate

      - name: Validate flows
        run: rela flow validate

      - name: Analyze data
        shell: bash
        run: |
          for check in cardinality properties validations; do
            status=$(rela analyze "$check" -o json | jq -r .status) || status="$status, exit $?"
            echo "$check: $status"
            [ "$status" = success ] || { rela analyze "$check"; exit 1; }
          done

      - name: Run tests
        run: rela test --require-tests

      - name: Build the manual
        run: rela-docs build manual/collection.md --strict --out site/manual.md
```

The analyze step prints the readable report before it fails, so the log
shows what to fix. `shell: bash` makes GitHub run the step with
`set -o pipefail`, which the exit code check needs.

Pin a release in place of `@latest` when you want the same checks on
every run.

To check `page{}` and `screenshot{}` in CI as well, build the manual with
`rela-deck-docs` from the rela-deck repository, and install Chrome on the
runner.
