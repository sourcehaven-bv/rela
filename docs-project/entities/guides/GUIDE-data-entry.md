---
id: GUIDE-data-entry
type: guide
title: "Data Entry Web App"
status: published
order: 10
audience: intermediate
summary: "Config-driven web UI for entity management"
---

The data entry application provides a web-based UI for creating, editing, and browsing entities
stored in a rela project. It is configured entirely through an `app.yaml` file placed
alongside your `schema.yaml`.

## Overview

An `app.yaml` file defines:

- **App metadata** - Name and description shown in the UI
- **Git settings** - Protected branches that require pull requests
- **Styles** - Color mappings for enum values displayed in lists and forms
- **Forms** - Create and edit forms for entity types, with fields and relation pickers
- **Lists** - Tabular views with sorting, filtering, and pagination
- **Views** - Read-only detail pages that traverse the graph to show related entities
- **Dashboard** - An overview page with query-driven cards showing counts, breakdowns, and tables
- **Kanbans** - Visual board views with drag-and-drop cards grouped by columns and optional swimlanes
- **Navigation** - Sidebar menu entries with optional grouping
- **Actions** - Quick operations (property mutations or Lua scripts) triggered from lists or the sidebar
- **Commands** - User-defined scripts triggered from the UI with streamed results
- **Documents** - Read-only rendered markdown panels attached to entity views, composed via shell commands or Lua scripts
- **User Defaults** - Per-user default values for properties and relations, configurable via Settings page

The file drives the entire UI without writing any code. The server reads `app.yaml` and
your `schema.yaml` together, validates them, and serves a fully functional CRUD application.

> **Renamed.** This file was called `data-entry.yaml`, and `RELA_DEV_USER` was
> called `RELA_DATAENTRY_USER`. rela refuses a project or environment that has
> only the old name. Rename the file with `git mv data-entry.yaml app.yaml`.

### Loading and saving feedback

The UI is deliberately quiet about waiting. rela usually runs against a local
or nearby server, so most requests finish in well under a tenth of a second —
fast enough that a spinner would appear and vanish before you could read it.
Rather than flash one, the UI shows **nothing at all** unless an operation is
genuinely slow:

- **Navigating** to another page shows a thin progress bar across the top of
  the window, but only once the page has taken about a quarter-second.
- **Saving, creating or searching** changes the button's own label — "Save"
  becomes "Saving…" — but only after about half a second. The button is sized
  in advance for both labels, so it never changes width or shifts the layout
  under your cursor.
- **Autosaving** a form shows a small status mark beside the section you are
  editing, which settles into a checkmark once the change is stored.
- **Background refreshes** — when someone else changes data you are looking at
  — update the page silently, without blanking what is already on screen.

If you see no indicator at all, the operation completed quickly. That is the
intended behaviour.

### Opening things in a new tab

Anything that navigates is a real link: list rows, kanban cards, search
results, side-panel entries, related-entity titles and quick-search results,
along with the Prev/Next, Edit and History controls on an entity page. So the
usual browser gestures all work as you would expect:

- **Cmd-click** (macOS) or **Ctrl-click** (Windows/Linux) opens it in a new
  background tab.
- **Middle-click** does the same.
- **Shift-click** opens it in a new window.
- **Right-click** offers "Open link in new tab", and hovering shows the target
  address in the status bar.

A plain click still navigates in place, without a full page reload. A new tab
opened this way keeps the context of the list you came from, so the
previous/next controls on the entity page still walk the same result set.

Buttons that change data — Delete in particular — stay buttons, since opening
one in a new tab would mean nothing.

Note that a list row is a link across its whole width, which means dragging to
select text inside a row is not possible; use the entity page for that.

### Undoing a delete

Deleting an entity in the web app can be undone for a short while. The
delete takes effect at once: the entity and its relations disappear from
lists, search, views and the API for everyone. The server keeps the rows
aside, and the Undo button in the confirmation message puts them back
exactly as they were.

After the undo window the server removes the rows for good. The window is
60 seconds by default. Two environment variables tune it:

| Variable | Default | Meaning |
|----------|---------|---------|
| `RELA_SOFT_DELETE_DELAY` | `60s` | How long a deleted entity can still be restored |
| `RELA_SOFT_DELETE_GC_INTERVAL` | `15s` | How often the server looks for deletes past the window |

Both take Go durations such as `90s` or `2m`. An invalid value falls back to
the default. An entity is removed between the delay and the delay plus one
interval after its delete.

While a deleted entity waits, it keeps its ID and its `unique:` values. A new
entity cannot take either, so an undo never fails because something else
took its place.

Undo covers only a delete of a whole entity from the web app. Deleting one
content state (`ID@face`), and deletes from the CLI, MCP or Lua, are
immediate and final. If one of those deletes or renames an entity at the
other end of a relation, that relation is dropped, and an undo brings the
entity back without it. On the filesystem backend the list of waiting deletes is
kept in `.rela/pending-deletes.json`, so it survives a restart.

The API behind Undo is `POST /api/v1/{plural}/{id}/restore`. It answers
`204 No Content` on success and `404` when there is nothing to restore. A
restore needs the same delete permissions the delete needed, on the entity
and on each of its relations. The caller must
also be able to read the entity, or be the user who deleted it; anyone else
gets the same `404` as for an ID that was never deleted.

### Who else is viewing

An entity page shows a round avatar in its header for each other person who
has the same entity open. Each avatar names the person and the tool they use,
for example `bob@example.com (data-entry)`. A mouse user sees that name as a
tooltip; a screen reader announces the whole group, with every person and
tool. An agent connected over MCP carries a small sparkles mark and is
announced with its tool. The header shows at most five avatars, and a `+N`
counts the rest.

- You never see yourself, from any tool.
- Every place that shows an entity's page counts as viewing it: the entity
  page itself, and previews such as the calendar preview, the flyout and the
  side panel.
- A person who closes the page stays listed for about 15 seconds.
- Presence is per content state. On a type with faces, people looking at
  another face are not shown.
- Anyone who can read an entity can see who has it open. Nobody else can.
- Presence needs a signed-in user. Visitors without an identity are never
  listed.

### Claims

A claim says that a person or an agent is working on an entity. Claims do not
block edits; they tell others to pick other work. A claim is made through the
API (`POST /api/v1/{plural}/{id}/_lease`) or the MCP tool `claim_entity`.

While an entity is claimed, its page, its list rows and its kanban cards show
a badge such as **Claimed by `bob@example.com` (triage)**. The part in brackets
is the label the claim gave, or the tool when it gave none. The status note
the claimer wrote is in the badge's tooltip for a mouse user, and a screen
reader reads it with the badge.

The badge appears and disappears without a reload. On a kanban board this
holds for the first 100 cards; cards further down update on the next change
to the entity or when you reload the page.

### Editing a body together

Several people can edit the same entity body at once. When you open the body
editor while someone else has it open, you join a shared editing session:

- Each person's typing appears in the other editors as they type. A labelled
  cursor shows where each of the others is.
- One editor in the session saves the shared text, about a second after the
  last change. The others do not save, so the session sends one save rather
  than one per person.
- Undo and redo undo only your own changes, not those of the others.
- Closing the editor leaves the session. Every editor saves what it holds
  when it leaves, and another editor in the session takes over saving.
- An editor saves only while it is connected. An editor that lost its
  connection cannot see the others' changes, so it waits until it is back.

Some rules apply:

- **You need permission to update the entity to join.** Without it, the
  editor does not join: you see the body as it was last saved, not the
  others' typing.
- **Losing access ends your part in the session.** The server checks your
  access about every 30 seconds and closes your connection when you may no
  longer read or update the entity. A connection also ends after two minutes
  and reconnects, so the check on joining runs again.
- **Your user id is your name in the session.** The labelled cursor shows your
  user id, for example `bob@example.com`, not the title of a person record.
  The server sets this label from your sign-in, so an editor cannot show a
  cursor under someone else's name or move someone else's cursor.
- **A save is attributed to the editor that saved it.** The history shows
  the user whose editor saved the shared text, which may hold text others
  typed.
- **References show the title you may see.** A reference to another entity
  shows each person the title their own permissions allow. One person's titles
  are never sent to the others.
- **Unsaved changes keep you out of a session.** If your editor holds a change
  that has not been saved yet, it saves on its own, as before.
- **A session that cannot start falls back.** If the session does not connect
  within about five seconds, the editor works on its own and saves as before,
  and a notice says so.
- **A dropped connection ends the session.** After about three minutes without
  contact, the editor saves what you typed, closes, and says so. Open it again
  to rejoin.
- **A new version of the app reloads the page once.** When the server runs a
  newer build than your page, the page saves your changes and reloads to join.
  If the reload does not help, the editor works on its own.

A session lives in the memory of the server process. It holds no data the
save does not also write, and a session nobody uses for five minutes is
discarded. A session whose shared text grows past 32 MiB is closed. A
restart ends every session: an editor opened before the restart saves what
it holds, closes, and says so. Open it again to start a new session.

If someone changes the same body without joining the session, for example
through the API or another tool, the save that follows merges the two
versions as described under autosave. The session's latest save is not a
conflict: an editor in the session may resend over it. An older version
restored from history is merged like any other change.

The desktop app has no shared editing. With the postgres backend and several
server processes, see "Multiple writers" in the postgres guide.

## Quick Start

### 1. Create app.yaml

Place an `app.yaml` in your project root (next to `schema.yaml`):

```yaml
version: "1.0"

app:
  name: "My Project"
  description: "Project management system"

forms:
  create_task:
    entity_type: task
    title: "New Task"
    body: true
    fields:
      - property: title
        label: "Title"
        required: true
      - property: status
        label: "Status"
        default: open

lists:
  all_tasks:
    entity_type: task
    title: "All Tasks"
    columns:
      - property: title
        label: "Title"
        sortable: true
        link: detail
      - property: status
        label: "Status"
        sortable: true
    create_form: create_task
    page_size: 25

navigation:
  - label: "Tasks"
    list: all_tasks
```

### 2. Start the Server

```bash
rela-deck -project /path/to/project
```

Or with a custom config path:

```bash
rela-deck -project /path/to/project -config /path/to/app.yaml
```

The server starts on port 8080 by default. Open `http://localhost:8080` in your browser.

`rela-deck` is the rela server with this web UI, Rela Deck. It is built and
released from the [rela-deck](https://github.com/sourcehaven-bv/rela-deck)
repository. It takes the same flags and environment variables as
`rela-server`, which serves the API without a UI. Each backend has its own
binary (`rela-deck-postgres`, `rela-deck-sqlite`).

## File Structure

```yaml
version: "1.0"            # Config format version

app:                       # Application metadata
  name: "..."
  description: "..."

git:                       # Git sync settings
  require_pr: [main]

styles:                    # Color mappings for enum values
  status:
    open: blue
    closed: gray

forms:                     # Create/edit form definitions
  form_name:
    entity_type: task
    ...

channels:                  # Optional: how channel messages are presented
  channel_type:
    messages:
      message_type:
        fields: [...]

lists:                     # List view definitions
  list_name:
    entity_type: task
    ...

views:                     # Detail view definitions
  view_name:
    entry:
      type: task
    ...

dashboard:                 # Optional overview page
  title: "Dashboard"
  cards:
    - title: "Open"
      query: "type:task status:open"
      display: count

dashboards:                # Optional named dashboards, same shape
  sales:
    title: "Pipeline"
    cards: [...]

header_buttons:            # Optional: hide built-in entity page buttons
  history: true
  add_to_pile: false

entity_panels:             # Optional: hide built-in entity page panels
  flow_runs: {permission: staff}

list_buttons:              # Optional: hide built-in list and search buttons
  add_to_pile: false

kanbans:                   # Kanban board views
  board_name:
    entity_type: task
    column_property: status
    ...

commands:                  # User-defined scripts
  export-json:
    label: "Export JSON"
    script: "jq '.' > /tmp/export.json"
    context: entity

navigation:                # Sidebar menu (supports groups)
  - label: "Dashboard"
    dashboard: true
  - group: "Tasks"
    items:
      - label: "All Tasks"
        list: all_tasks

ui:                        # Optional: settings each UI keeps for itself
  deck:
    quick_entry: {...}
    about: {...}
```

### Settings for one UI (`ui:`)

Most of `app.yaml` is served by the API, so every UI can use it. The
`ui:` block holds the settings only one UI reads. Each key under `ui:` is the
name of a UI, and its value belongs to that UI. The name is lower case,
starts with a letter, and has at most 32 letters, digits and dashes.

The Deck web app and desktop app read `ui.deck`, which holds
[quick entry](#quick-entry-uideckquick_entry) and
[the About dialog](#the-about-dialog). A server built with Deck checks
`ui.deck` when it loads the file. It keeps the block of any other UI, such as
`ui.sail`, without checking it, and logs a warning for it. A server that
links no UI validators warns for each block under `ui:` and leaves it unchecked.

Older files had `quick_entry:` at the top level and `about:` under `app:`.
The server still loads them: the `ui-sections-to-ui-deck` migration moves
both keys to `ui.deck` in memory, and the server logs a warning.
`rela migrate` moves them in the file, and so does the first save in the
Configure space. When a key is set in both places, loading fails
with a message that names the new place; merge the two by hand.

### Reloading the file while the server runs

The server watches `app.yaml` and reloads it when the file changes. A
reload runs the same checks as startup. The file must parse and pass validation
against the schema. Every `script:` it names for an action, a document or an
`export_render` override must exist.

If a check fails, the server rejects the reload and keeps serving the previous
config. It logs the error and sends it to open browsers, which show it as an
error message. Fix the file and save it again. The first save that passes the
checks is applied.

Some settings are read only at startup. A reload accepts changes to them, but
they take effect only after a restart:

- the `git:` block;
- `app.name` and `app.description` where they form the OpenAPI title and
  description;
- on the PostgreSQL backend, the derived indexes for static dashboard and
  next-action queries.

## App

Display metadata shown in the header:

```yaml
app:
  name: "Support Tickets"
  description: "Internal ticket management system"
```

| Field         | Description                      |
| ------------- | -------------------------------- |
| `name`        | Application title in the header  |
| `description` | Subtitle shown below the title   |
| `logo`        | An image of the app for the pages shown before a workspace loads, such as a suspended or archived workspace. A path starting with `/` or an `https://` URL. Without it those pages show `name`. The sidebar logo is the one uploaded on the Settings page. |
| `default_world` | Deprecated alias for the schema's `default_world:`; must name the same world. See [Worlds in the web app and API](#worlds-in-the-web-app-and-api) |

The browser tab title reads `<page> · <name>`, for example
`Orders · Support Tickets`. The page part is the title the page shows: the
list, board, dashboard, document, form or custom app title, the entity title
on an entity page, or the name of a built-in screen such as Search. A page
without a title shows `name` alone. When the inbox has mentions or entries
waiting on you, their count comes first: `(3) Orders · Support Tickets`.

### The About dialog

The About button in the sidebar footer opens a dialog with `name` as its
title, `description` (or, without it, the schema's `description`) as its
text, and the version and links of `ui.deck.about:` below it:

```yaml
app:
  name: "Support Tickets"
  description: "Internal ticket management system"
ui:
  deck:
    about:
      version: "2026.11"
      links:
        - { label: Help, url: "https://help.example.com/" }
        - { label: Terms of use, url: /terms }
```

| Field           | Description |
| --------------- | ----------- |
| `version`       | Free text shown as "Version 2026.11". rela shows no version of its own. |
| `links`         | Links shown in order, each opening in a new tab. `label` and `url` are required; `url` is a path starting with `/` or an `https://` URL. |

The button shows only when the dialog has a description, a version or a
link. `builtins: { about: { hidden: true } }` hides it, or shows it only to
holders of a permission (see [Built-in sidebar rows](#built-in-sidebar-rows-builtins)).
An unknown key, a link without a label, and a link that is not a path or an
`https://` URL fail to load.

### Interface language

The web app's menus, buttons and messages are available in English and Dutch.
Set `language` to choose the default for everyone who opens the app:

```yaml
app:
  name: "Support Tickets"
  language: nl
```

| Field      | Description                                                                  |
| ---------- | ---------------------------------------------------------------------------- |
| `language` | A BCP 47 language tag such as `nl` or `nl-BE`. Supported languages: `en`, `nl`. |
| `languages` | The languages users may pick, such as `[en]`. Base languages only, from the supported ones. Empty means all. |

The app picks the language in this order:

1. the user's own choice under **Settings > Language**, kept in that browser;
2. `app.language`;
3. the browser's preferred languages, first supported one wins;
4. English.

With `languages`, only those languages count at each step, and the first one
replaces English as the last step. `app.language` must be one of them. With a
single language the Settings page shows no language choice:

```yaml
app:
  name: "Support Tickets"
  language: en
  languages: [en]
```

The language also decides how dates and numbers are written. A region in the
tag (`nl-BE`) is used for that formatting. A tag that is not valid BCP 47, or
names a language without a translation, fails the config check.

Set `time_zone` to an IANA time zone name, such as `Europe/Amsterdam`, to
show dates and times in that zone on every device. Without it, each device
uses its own time zone. A name that is not an IANA time zone fails the config
check.

```yaml
app:
  language: nl
  time_zone: Europe/Amsterdam
```

Text you write in the configuration, such as entity type labels, list and form
titles and navigation groups, is shown as you wrote it. It is not translated.
The Configure space and the Settings page are not translated yet and stay in
English.

### PlantUML diagrams

Set `plantuml_server_url` to render ` ```plantuml ` fenced code blocks as
diagrams. Leaving it unset (the default) disables the feature: those blocks
render as plain code and no diagram source leaves the browser.

```yaml
app:
  name: "Support Tickets"
  plantuml_server_url: "https://plantuml.internal.example.com"
```

| Field                 | Description                                          |
| --------------------- | ---------------------------------------------------- |
| `plantuml_server_url` | Base URL of a PlantUML server. Empty = disabled.     |

Rendering happens on the server you name here: the browser encodes the diagram
source into the image URL it requests. **That source is your content**, so point
this at a server you trust — it is deliberately not defaulted to the public
`plantuml.com`, which would publish private diagrams to a third party.

For the same reason `http://` is accepted **only for loopback hosts**
(`localhost`, `127.0.0.0/8`, `::1`), which covers the common case of running
PlantUML as a local sidecar. Any other host must use `https://`, because a
cleartext request exposes the diagram source to everything on the network path.
A hostname that merely looks local (`localhost.example.com`) is treated as
remote. Invalid combinations are rejected when the config loads, not silently at
render time.

The check covers the URL you configure, not where it ends up: an `https://` URL
whose server redirects to `http://` still sends the source in cleartext, and
rela cannot see that. Point this at a server you control.

## Git

Configure git synchronization behavior:

```yaml
git:
  enabled: true
  mode: direct              # "direct" or "pr"
  branch: main              # Branch to sync with (direct mode)
  base_branch: main         # Branch to rebase onto (pr mode)
  push_branch: feature/data # Branch to push to (pr mode)
  fetch_interval: 30        # Background fetch interval in seconds (0 = disabled)
  require_pr: [main, production]
```

| Field            | Description                                                           |
| ---------------- | --------------------------------------------------------------------- |
| `enabled`        | Enable git sync features (status bar, sync button)                    |
| `mode`           | `direct` pushes to the same branch; `pr` rebases onto base and pushes to a separate branch |
| `branch`         | Target branch for direct mode (default: `main`)                       |
| `base_branch`    | Branch to rebase onto in PR mode                                      |
| `push_branch`    | Branch to push to in PR mode                                          |
| `fetch_interval` | Seconds between background fetches (0 disables background fetch)      |
| `require_pr`     | List of branch names where direct push is blocked (protected branches) |

### Sync behavior

When git is enabled, the UI shows a status bar with:

- Current branch name
- Number of local changes (uncommitted files in `entities/` and `relations/`)
- Number of remote commits ahead
- Conflict indicator if a rebase conflict is in progress

The **Sync** button performs:

1. Stage all changes in `entities/` and `relations/`
2. Commit with an auto-generated message describing the changes
3. Fetch from remote
4. Rebase onto the target branch (if behind)
5. Push to the remote

If a rebase conflict occurs, the status bar shows a conflict indicator and provides options to
resolve conflicts or abort the rebase.

When editing on a protected branch, the UI shows a banner suggesting the user create a working
branch. Commits are auto-created on every entity change, but push is blocked until the user
switches to a non-protected branch.

## Remotes

When the project syncs with other rela instances through `remotes.yaml`,
the app shows them on the Remotes page. The sidebar footer links to it.

- **`/remotes`** lists every remote: its URL and settings, where its
  credential is read from (never the credential itself), the last and next
  pull, failures in a row, and how many linked rows and conflict entries you
  may read.
- **`/remotes/<name>`** lists the remote's conflict list. Each entry shows
  the row, the field, the reason, the cause or fallback when there is one,
  and the remote's value. A `superseded` entry under
  `superseded_retention: 0` says that the overwritten value was not kept.

The page needs the `remote:sync` permission, and it shows only the entries
whose local row and field you may read. Each entry offers the actions that
apply to it:

| Action | Applies to | Effect |
| --- | --- | --- |
| Keep local | `both_changed`, `refused`, `uncertain`, `remote_deleted` | The next sync sends the local value. On an uncertain create it sends the row again. On `remote_deleted` the next sync creates the row on the remote again, as a new remote row. A relation is refused when one of its ends is no longer linked to the remote. |
| Take remote | `both_changed`, a refused update, and `remote_deleted` | The next sync writes the remote value here. Needs edit rights on the field. On `remote_deleted` the next sync deletes the row here, so it needs the right to delete the row instead. |
| Dismiss | `superseded` | Removes the entry; changes no data. |
| Link | `uncertain` create | Links the local row to the remote row you name as `type/id`. Needs edit rights on the fields the create sent. |

Keeping the local side of an uncertain create asks first: if the first
create did reach the remote, sending again makes a second copy there. When
the remote has the row, use Link instead.

The page never starts a sync. The next scheduled pull applies what you
decide, and the page shows when that is. See
[Two-way sync](remote-sync-two-way.md#the-conflict-list) for the reasons and
actions, and the [API reference](data-entry/api-reference.md#remote-sync-_remotes)
for the routes.

## Styles

Map enum values to colors for visual display in lists and forms:

```yaml
styles:
  status:
    draft: gray
    review: blue
    approved: green
    active: green
    retired: gray

  priority:
    critical: red
    high: orange
    medium: yellow
    low: green
```

The key is the custom type name (as defined in `schema.yaml` under `types:`). Each value maps
to a color name. These colors are applied everywhere that enum value appears: list cells, badges,
and form select options.

### Color names

A color name takes one of three forms:

| Form | Example | Meaning |
| ---- | ------- | ------- |
| Hue | `red` | The hue's badge color, a light tint with readable text. |
| Hue and shade | `red/700` | One exact shade from the Atlas UI kit. |
| Your own name | `risk-critical` | A color you define under `palette.colors`. |

The hues are `grey`, `red`, `orange`, `yellow`, `green`, `teal`, `blue` and
`purple`. `orange` and `yellow` are two different colors. Four aliases are
accepted too: `gray` and `slate` are `grey`, `amber` is `orange`, and `violet`
is `purple`.

This is the one list of color names. Every key that takes a color accepts
every hue and alias: `styles:`, a list group's `color`, and the `color` of a
calendar, gantt or sankey source. `styles:`, the dashboard matrix and a list
group's `color` also take a shade or your own name.

Every hue except `purple` has the shades `50`, `100`, `200`, `300`, `400`,
`500`, `600`, `700`, `800` and `900`. `50` is the lightest and `900` the
darkest. A shaded badge fills with that shade, and rela picks black, white or
dark grey text so that the text meets WCAG AA (4.5:1) on it. A kanban column
or list group heading uses the shade for its dot.

In dark mode the shades mirror: `red/900` shows what `red/50` shows in light
mode, `red/800` what `red/100` shows, and so on. So a value that stands out in
light mode stands out in dark mode too. To pick a different dark color for one
shade, set it under `palette.dark.colors`:

```yaml
palette:
  dark:
    colors:
      red/700: '#ff8a80'
```

A user's own palette with a `dark:` block replaces the project's `dark:`
block as a whole, including these overrides.

Your own colors go under `palette.colors`. Give each a `light` color and,
optionally, a `dark` one; without `dark`, dark mode uses the light color.
rela picks the text color automatically, in each theme:

```yaml
palette:
  colors:
    risk-critical: {light: '#7a0010', dark: '#ff6b6b'}
    brand: {light: '#0f6e5c'}

styles:
  risk_level:
    critical: risk-critical
    high: red/700
    medium: orange
    low: teal/300
```

A name under `palette.colors` uses lower-case letters, digits and hyphens, and
starts with a letter. It cannot be a hue, `gray`, or one of the tones
`success`, `warning`, `error`, `info` and `new`. Colors are written as `#rgb`
or `#rrggbb`; transparency is not allowed, because rela could not then promise
readable text.

The app refuses to load a configuration that uses an unknown color name, an
unknown shade (such as `red/750` or `purple/500`), or an invalid hex color.
The error names the style entry, so you can find it.

### Palette

The built-in colors follow the Atlas UI kit, using the shades that meet WCAG
AA. To change what the hue colors look like, set a `palette:` block. `accent` colors
buttons, links and selection. Each entry under `badges` colors the badges and
kanban column dots of that style color:

```yaml
palette:
  accent: '#0f6e5c'
  badges:
    green: '#1a7f37'
    orange: '#9a4400'
```

Only the values you set change; everything else keeps the built-in look.
`purple` is drawn with the accent. `badges` changes the hue colors only;
a shade such as `red/700` keeps its kit value. These values apply to the light theme. For
dark mode, set them under `dark:`; without that, dark mode keeps its built-in
colors. Text drawn in these colors must stay readable, so check each one against
WCAG AA (4.5:1 for text on a white background).

For customisation beyond palette and theme — arbitrary CSS, JavaScript and
assets against rela's own UI, from a `custom/` directory in your project — see
[Operator customisation hooks](customisation.md). That is an explicitly
best-effort escape hatch; the palette/theme system remains the supported path
for ordinary branding.

## Display names

Every entity's display name — the human-readable string shown in
lists, cards, side-panel breadcrumbs, related-entity links, and
search results — comes from the entity type's *primary property*.
Set it with `display_property` in `schema.yaml`:

```yaml
# schema.yaml
entities:
  applicatie:
    label: Applicatie
    display_property: naam
    properties:
      naam:
        type: string
        required: true
```

Without `display_property`, rela auto-derives one from
`title` / `name` / `label` (then any required string property,
alphabetical). That's brittle for non-English schemas — pin it
explicitly. See [GUIDE-schema.md → Display
name](schema.md#display-name) for the schema-side rules
(allowed types, validation diagnostics).

Where the display name shows up in the data-entry app:

- **List columns**: a column with `link: detail` renders the entity's
  display name as the link text.
- **Cards**: card titles (in `display: cards` sections, kanban cards,
  related-entity widgets).
- **Breadcrumbs**: the side panel and form headers show the display
  name above the ID.
- **Related-entity links**: every relation widget that renders linked
  entities uses the display name as link text.
- **Search results**: each result row shows the display name first.

When the display value is empty, missing, or `nil`, the UI falls
back to the entity ID — never an empty string.

## Forms

Forms define the UI for creating and editing entities. Each form is a named entry under `forms:`.

### Basic Form

```yaml
forms:
  create_ticket:
    entity_type: ticket
    title: "New Ticket"
    description: "Submit a new support ticket"
    body: true

    fields:
      - property: title
        label: "Title"
        placeholder: "Brief summary..."
        required: true

      - property: priority
        label: "Priority"
        default: medium

    relations:
      - relation: belongs-to
        direction: outgoing
        target_type: category
        label: "Category"
        widget: select
```

### Form Fields

| Field            | Type   | Description                                               |
| ---------------- | ------ | --------------------------------------------------------- |
| `entity_type`    | string | Entity type this form operates on (must exist in schema) |
| `title`          | string | Form heading                                              |
| `description`    | string | Help text shown below the heading (Markdown)              |
| `mode`           | string | `"edit"` for edit forms (omit for create forms)           |
| `body`           | bool   | Show a markdown body editor. A create form shows it only with `true`; the type's template body is still applied on save |
| `fields`         | list   | Property fields                                           |
| `relations`      | list   | Relation picker fields                                    |

### Field Options

Each entry in `fields:` configures one property input:

| Field         | Type              | Description                                                    |
| ------------- | ----------------- | -------------------------------------------------------------- |
| `property`    | string            | Property name from the schema                               |
| `label`       | string            | Display label (defaults to property name)                      |
| `placeholder` | string            | Placeholder text for empty inputs                              |
| `help`        | string            | Help text shown below the field (Markdown)                     |
| `hint`        | string            | Longer help behind an info button next to the label (Markdown) |
| `required`    | bool              | Field must be filled before submission                         |
| `default`     | string            | Default value for new entities; `$user` is the signed-in user  |
| `hidden`      | bool              | Include in form data but hide from UI                          |
| `widget`      | string            | Input widget type (see below)                                  |
| `span`        | int (1-12)        | Width on the layout grid; omit for full width (see below)      |
| `transitions` | map[string]list   | Allowed state transitions for enum fields (edit forms only)    |

A property field with `default: $user` opens with the signed-in user's id,
the `user` that `GET /api/v1/_me` returns. The field stays empty when the
server cannot identify the user. A `prop.<name>` query parameter still takes
precedence, and the form never overwrites a value the user has typed.

```yaml
fields:
  - property: owner
    default: $user
```

### Help texts

A form has five places for help. Each takes Markdown, so a help text can hold
a link, a list or emphasis. The output is sanitized, as for list headers.
Keep to links, lists and emphasis: help text has no styling for headings,
code blocks or tables.

Write links as full URLs (`[guide](https://example.org/guide)`). A link
leaves the form with a full page load, and a path such as `/entity/...` does
not resolve when rela serves the project under a path prefix, as the desktop
app does.

| Key | Where | Shown |
| --- | --- | --- |
| form `description` | Below the form heading | Always |
| step `description` | Below the step heading | Always |
| step `details` | Below the step description, behind a "More information" toggle | Collapsed until opened |
| field or relation `help` | Below the input | Always |
| field or relation `hint` | Behind an info button next to the label | Hidden until the button is pressed |

Use `help` for one short sentence the user needs every time. Use `hint` for
longer guidance that would crowd the form, such as an explanation of a legal
term. A field with no `help` shows the property's `description` from the
schema instead; a relation shows the relation type's `description`. That
description renders as Markdown too.

A step uses `details` rather than `hint` because its longer guidance has room
as a block below the step description, where a field's label row has room
only for a button.

```yaml
forms:
  new_processing_record:
    entity_type: processing-record
    description: "Register a processing activity under Article 30 GDPR."
    steps:
      - title: "Purpose"
        description: "Why are the personal data processed?"
        details: |
          A purpose must be **specific** and **explicit**. Name one purpose
          per record; see the [purpose guide](https://example.org/purpose).
        fields:
          - property: purpose
            help: "One sentence, in plain language."
            hint: |
              Avoid vague purposes such as "improving our services".
        relations:
          - relation: has-legal-basis
            target_type: legal-basis
            help: "Pick the basis from Article 6."
```

> **Labels are authored, never derived.** When `label` is omitted the raw
> property name is displayed — rela never converts `laatste_contact` into
> `Laatste Contact`. Any such conversion would encode an English orthographic
> convention (word splitting, capitalization) into a schema that is
> deliberately language-neutral, and it is wrong for most languages. Write the
> label you want, in your project's own language. The same rule applies to list
> column headers, relation field labels, view-section fields, and Lua flow
> fields. `rela migrate` will never remove a `label:` you have written.

### The Markdown Body Editor

When a form sets `body: true`, the entity's markdown content is edited in a
WYSIWYG editor: headings, lists, tables, quotes, links, dividers and code
blocks render as they will appear on the entity page rather than as markdown
source.

**The file on disk stays markdown.** The editor parses the body when it opens
and writes markdown back when you save. Opening an entity and saving it
without changing anything writes nothing at all — the editor compares what it
would produce against what it read, and keeps the original bytes when the
meaning is unchanged. Your formatting is not rewritten just because you looked
at a page.

**Toolbar.** Bold, italic, strikethrough, inline code and link; headings 1-3;
bullet, numbered, task and quote blocks; code block; table; divider; undo and
redo. A button is
highlighted when the cursor is already inside that formatting, and pressing it
again removes it. A button that cannot apply where the cursor is — a heading
inside a list item, for instance — is greyed out rather than silently doing
nothing.

**Task lists.** The task-list button turns the current line into a checkbox
item, and pressing it again turns it back into an ordinary one. You can also
type `[ ]` followed by a space at the start of an existing list item. Click a
checkbox to tick or untick it; the change is part of the document, so it saves
with the rest of your edits and undoes with Ctrl-Z. In markdown these are the
usual `- [ ] open` and `- [x] done` lines.

**Tables.** Put the cursor in a table and a second group of buttons appears:
insert row above/below, insert column left/right, delete row, delete column,
delete table. A GFM table must keep its header row and at least one body row,
so the operations that would break that are disabled.

**Links to the web.** Select some text and press the link button to give it a
target; with no selection, the dialog asks for the text as well. Put the cursor
in an existing link and a small panel appears below it showing the address,
with Edit and Remove. The toolbar covers the same ground without a pointer:
with the cursor in a link, the link button reopens the dialog to change the
address, and a remove-link button appears beside it. Pasting a web address over
selected text turns that text into a link rather than replacing it.

Only `http`, `https` and `mailto` addresses are accepted, and anything else is
refused with a message rather than saved. A bare host is completed for you —
`example.com` becomes `https://example.com` — but a relative path like
`/other/page` is refused, because an entity body is read on several surfaces
that do not share a base URL, so a relative target has no stable meaning.
A `mailto:` address keeps the address and drops any `?subject=` or `?bcc=`
parameters.

This applies to links you *create*. A link already in a file is left exactly as
written, even if its address uses a scheme the editor would not accept — your
stored content is never rewritten behind your back. Such a link is not
clickable anywhere in rela.

**Linking to another entity.** Type `@` followed by part of a title or ID to
open a completion menu, then Enter or click to insert. The toolbar's
connected-nodes button opens a searchable picker for the same thing.

Matching is fuzzy and spans the title and the ID together, so you do not have to
remember which one a word came from: `@fancy-rank` finds "FancyReport ranking
fix", and a partial ID still puts an exact or prefix match at the top.

**Narrowing by type.** A bare `@` lists the entity types, and they start
narrowing from the very first letter you type: `@t` offers the types beginning
with "t", and the three closest stay on offer above the results. Pressing
Enter on a type (or clicking it) does not insert anything — it scopes the search
to that type and shows it as a chip, so the next thing you type only matches
entities of that type. This is the way to reach an entity when you remember its
type and only a fragment of its title. Once the query is longer than about six
characters the types drop away, since by then you are plainly naming an entity
rather than browsing.

To drop the scope, press Backspace until the query is empty and then once more;
the chip clears and the search widens again. A space still closes the menu
entirely, so an `@` in ordinary prose leaves nothing hanging open.

A reference is stored as a plain code span — `` `TKT-007` `` — and displays as
the entity's title, so the file stays readable outside rela and the title
cannot go stale. Titles you see are the ones you are permitted to see: a
reference to an entity your ACL role cannot read stays as the bare ID.

A reference names an entity, not a face. For a type with faces it resolves in
the world you are reading in, like any bare ID: the reference shows the title
of the face that world serves among the faces you may read, and the link opens
the entity in that same world.

### File Properties on Forms

A `file`-type property renders a file control: pick or drag a file, see its
name, size and (for images) a preview, and remove it. It works on both **create
and edit** forms.

On an **edit** form the pick uploads immediately — the entity exists, so the
bytes go straight to it.

On a **create** form there is nothing to upload *to* yet. An attachment is
stored against an entity id, and the id does not exist until the entity is
saved, so the form **stages** your pick and uploads it right after the create
succeeds. In practice this is invisible: you fill the form, attach a file, press
Create, and the entity is saved with its file. Two details are worth knowing:

- A staged file is marked **"Pending save"** until it is uploaded, and counts
  toward the property's `max` while staged.
- Because the upload is a second step, it can fail on its own (a file over the
  size limit, or one your scan policy rejects). If that happens the entity is
  **still created**: you land on it, and the message names the files that did
  not attach so you can re-attach them there, on the entity's own file control.
  Nothing is silently dropped — but the failed files do have to be picked
  again, since the form that held them is gone by then.

A `file` property with `display: {image: true}` in `schema.yaml` is an image
(see "Image" under Display formats in the schema guide). Its form control
shows a larger preview with replace and remove actions and offers only image
files, and the entity page shows the image as a preview. In a list, name the
property as an ordinary column and it shows as a small thumbnail:

```yaml
lists:
  companies:
    entity_type: company
    columns:
      - property: title
        link: detail
      - property: logo
```

An image column is as wide as its thumbnail, not as a text column. List the
image column **before** the title column to show it as a leading avatar, left
of the title; it is then part of the title cell and is not repeated as a
column. The title column is the one with `link`, else the first column. With
no `link` set, a first column that is an image is itself the title. An image
column after the title is an ordinary narrow column.

Attachments inherit the owning entity's permissions: if you may not update the
entity, you may not attach to it. A `fields:` rule that makes the file field
read-only also blocks adding or removing its files.

### Field Layout (`span`)

Fields lay out on a **12-column grid**. A field with no `span` takes the full
row, so a form or view section reads as one scannable column by default — you
have to author nothing to get a sensible layout.

Set `span` to put related fields side by side:

```yaml
fields:
  - property: title # full width (no span)
  - property: description
    widget: textarea # full width
  - property: priority
    span: 4 # ┐
  - property: reporter
    span: 4 # ├ three across one row (4+4+4 = 12)
  - property: assignee
    span: 4 # ┘
  - property: due_date
    span: 6 # ┐ two across the next row
  - property: estimated_hours
    span: 6 # ┘
```

`span` works the same way on form fields and on view-section fields, so the
model is worth learning once.

**Adjacency is something you declare.** Two fields share a row because you said
they belong together — not because the browser window happened to be wide
enough. That is the point: a layout that regroups itself at different window
sizes is not a layout you can reason about.

Row behaviour, all deliberate:

- **A row that doesn't add up to 12 leaves the remainder empty.** Two `span: 5`
  fields occupy 10 columns and the last 2 stay blank; fields do not stretch to
  close the gap.
- **A field that doesn't fit wraps to the next row**, leaving the remainder of
  the previous one empty. `span: 8` followed by `span: 6` gives you two rows.
- **On narrow screens every field goes full width.** A `span: 4` date input on a
  phone would be unusable, so the grid collapses to one column below 640px.
- **Long-form values ignore `span`** on entity detail pages: a paragraph
  squeezed into a third of the row is unreadable whatever the config says.

A `span` outside 1-12 is a **config error at startup**, reported with the
offending field's position — rela will not silently round it or ignore it:

```text
form "create_ticket": field[3]: span 13 is out of range (must be 1-12, or omitted for full width)
```

A `span` on a **relation** is also an error: relation widgets (card lists,
searchable pickers) always take the full row, so a narrow one would break them.

### Widget Types

| Widget     | Description                                      | Use For                        |
| ---------- | ------------------------------------------------ | ------------------------------ |
| *(default)* | Auto-detected from property type                | Strings, enums                 |
| `text`     | Single-line text input                           | Short strings                  |
| `textarea` | Multi-line text area                             | Descriptions, notes            |
| `number`   | Numeric input                                    | Integers                       |
| `date`     | Date picker                                      | Date properties                |
| `datetime` | Date + time picker                               | Datetime properties            |
| `checkbox` | Toggle checkbox                                  | Boolean properties             |

When no widget is specified, the system auto-detects from the property's type in the schema:
enum types render as a `<select>`, booleans as checkboxes, dates as date pickers, `datetime`
properties as date+time pickers, and everything else as text inputs.

`widget: select` and `widget: multi-select` are deprecated on a form property field and fail
at startup. Remove the `widget:` line from the field. The form then shows a select for a
property with values and a multi-select for a list property. The message names the form and
the field:

```text
form "new_task": field[1] property "status": "widget: select" is deprecated; remove the
"widget: select" line from this field. Without it the form picks the control from the
schema: a select for a property with values, a multi-select for a list property
```

A relation's `widget:` (`select`, `multi-select`, `cards`, `search`) is still a choice and
is not affected.

### Typing a date in words

A `date` field has a text box beside its date picker. Type a date in words, in
English or Dutch, and the picker shows the date at once. Press Enter or leave
the box to keep it. Both languages work whatever the interface language is.

| You type | Means |
| --- | --- |
| `today`, `tomorrow`, `yesterday`, `vandaag`, `morgen`, `overmorgen` | That day |
| `friday`, `next friday`, `last friday`, `vrijdag`, `volgende vrijdag` | That weekday; `next` never means today |
| `in 3 days`, `over 2 weken`, `3 days ago`, `+3d`, `-1w`, `+3` | An offset; a bare number counts days |
| `next week`, `volgende maand`, `komende week` | The same day a week, month or year on |
| `5 march`, `march 5`, `5 mrt 2027` | That day; without a year, the next one |
| `5/3`, `5/3/27`, `5-3-2027` | Day first, then month |
| `end of month`, `einde van de maand` | The last day of this month |

A phrase the box does not understand changes nothing. It is marked invalid
and a message explains what to try. A two-digit year is read only after a
slash, so `26-11-24` is refused rather than guessed.

### Datetime fields and time zones

A `datetime` property renders as a native date + time picker. Because a
datetime is a specific instant, the field must communicate which time zone the
entered wall-clock time means:

- **Values are stored as UTC** (RFC3339, e.g. `2026-07-13T12:30:00Z`). The
  widget converts between your local wall-clock time and UTC as you type.
- **The field shows the active time zone** beneath the input ("Times shown in
  `Europe/Amsterdam`"), so the interpretation is never hidden.
- **The display time zone is configurable** on the **Settings** page under
  *Display timezone*. It defaults to your browser's time zone and applies to
  every datetime field. It is a **display-only** preference stored in your
  browser — changing it re-labels existing values but never rewrites the stored
  UTC instant.
- **Editing is non-destructive.** Viewing an entity, or saving an unrelated
  field, never rewrites a datetime you didn't touch — so values authored in a
  different time zone don't produce spurious diffs.

Note: a value that is exactly midnight UTC (e.g. a bare `2026-07-13` written by
hand and interpreted as `2026-07-13T00:00:00Z`) displays on the **previous
evening** in time zones west of UTC. The picker itself always writes a full
instant, so this only affects hand-authored midnight values.

### ID Controls on Create Forms

Create forms adapt to the entity type's `id_type` and `id_prefix` / `id_prefixes`
configuration in the schema. The user-facing UI is generated automatically —
no extra form configuration is required.

- **Single-prefix types** (`id_prefix: "TKT-"`): no extra controls. The form
  submits and the server assigns the next ID.
- **Multi-prefix types** (`id_prefixes: ["DEC-", "ADR-"]`): the create form
  renders a **Prefix** dropdown so the user picks which prefix the new entity
  should use. The server validates the chosen prefix against the declared
  list — unknown values are rejected with a 422.
- **Manual ID types** (`id_type: manual`): the create form renders a required
  **ID** text input that is sent verbatim as the entity's ID. If the type also
  declares one or more prefixes, the supplied ID must start with one of them
  and include a non-empty suffix. The edit form shows the ID as a read-only
  display; renaming uses the dedicated rename flow.

### Create & add another

Create forms carry a secondary **Create & add another** action beside the
primary **Create**. It creates the entity exactly as Create does, then — instead
of navigating to the new entity — stays on the form and clears it for the next
record. Use it when entering a batch: ten tasks, a stack of contacts, a set of
notes.

The created entity's ID is named in a confirmation toast, since you are not
taken to it.

The reset is **clean**: every field goes back to its schema default, its
form-level `default`, and any `prop.*` / `rel.*` / `link_*` pre-fill in the URL
(those survive because the action does not navigate, so the query string is
unchanged). The body/content is always cleared.

To carry a value across records, mark the field or relation with
`keep_on_add_another`:

```yaml
forms:
  new-task:
    entity_type: task
    fields:
      - property: project
        keep_on_add_another: true   # batch context — survives to the next record
      - property: title             # cleared, like everything unmarked
    relations:
      - relation: assigned-to
        keep_on_add_another: true
```

Notes:

- The default is `false` — a clean reset. This is the safe direction: a field
  you forgot to mark costs one re-entry, whereas a field wrongly carried over
  writes a stale value into every subsequent record without saying so.
- It applies to **relations** as well as properties. The batch context worth
  keeping is often a relation (a project, an assignee), not a property.
- It is rejected on a `hidden: true` field at config load — a hidden field has
  no entered value to keep, so use `default` there instead.
- It has no effect on edit forms, which autosave per field and have no
  Create button.
- The action is not offered on the inline-create modal reached from a relation
  picker: that flow exists to create exactly one entity and link it.

### State Transitions

For edit forms, you can restrict which enum values are selectable based on the current value:

```yaml
fields:
  - property: status
    label: "Status"
    transitions:
      open: [in-progress, closed]
      in-progress: [open, resolved]
      resolved: [closed, in-progress]
      closed: [open]
```

Each key is a current value; its list contains the values the user can transition to. The current
value is always implicitly included. If `transitions` is omitted, all enum values are shown.

### Relation Fields

Each entry in `relations:` configures a relation picker:

| Field          | Type   | Description                                                    |
| -------------- | ------ | -------------------------------------------------------------- |
| `relation`     | string | Relation type name from the schema                          |
| `direction`    | string | `"outgoing"` or `"incoming"` — inferred when omitted; required for self-referencing relations (see below) |
| `target_type`  | string | Entity type of the related entity                              |
| `label`        | string | Display label                                                  |
| `help`         | string | Help text shown below the picker (Markdown; see [Help texts](#help-texts)) |
| `hint`         | string | Longer help behind an info button next to the label (Markdown) |
| `required`     | bool   | At least one relation must be selected                         |
| `default`      | string | Entity that a new item starts with: an entity id, or `$user` (see below) |
| `widget`       | string | `"select"`, `"multi-select"`, `"cards"`, or `"search"` (auto-detected) |
| `properties`   | list   | Editable properties on the relation (only with `cards` widget) |

**Default:** `default: $user` starts a new item with a link to the signed-in
user's entity. An entity id starts it with that entity. The user can change or
remove the link before saving.

```yaml
relations:
  - relation: has_owner
    default: $user
```

`$user` needs `user_entity_type` in `acl.yaml`. Without it the field starts
empty. The field also starts empty when:

- the user has no entity;
- the entity does not exist, or the user may not read it;
- the entity's type does not fit the field;
- the default could not be looked up. The form then shows a warning.

A value from a template, from a list's `assign` or from the link that opened the
form wins over the default. Editing an existing item never applies the default,
and saving checks the user's rights as always.

Loading fails when an incoming relation has a default, when two fields of a form
set one for the same relation, or when the id names a face.

**Relation widget types:**

| Widget         | Description                                                  |
| -------------- | ------------------------------------------------------------ |
| `select`       | Dropdown listing all entities of the target type (pick one)  |
| `multi-select` | Tag-style picker for selecting multiple entities             |
| `cards`        | Card-based UI with inline property editing (auto-selected when relation has properties or content) |
| `search`       | Type-ahead search field for large entity sets                |

Widget is auto-detected based on schema: if the relation type has `properties` or `content: true` defined,
the UI uses `cards`. Otherwise, cardinality determines `select` vs `multi-select`.

**Inline creation:** A `+ New <Type>` button appears in the relation widget when you need to link
something that does not exist yet. Clicking it opens the target type's create form in a modal,
and the new entity is selected for linking — all without leaving the form you are filling in, so
your in-progress input is preserved.

There is no configuration for this. The button appears for a target type when **both** hold:

1. the current user has permission to `create` that entity type, and
2. a form is registered for that type.

That means you control it the same way you control everything else: by registering (or not
registering) a form for the type, and through `acl.yaml`. This mirrors how the side panel's "Add"
buttons already resolve their form.

Because a create form is an ordinary form definition, **a deliberately small form gives a small
inline modal** — if you want inline creation to ask for a title and nothing else, register a form
with just that field. The form definition *is* the "which fields" mechanism.

Two details worth knowing:

- If a type has only an `mode: edit` form, that form is used (an edit form works for creation when
  no entity id is supplied). Register a dedicated create form if you want different fields.
- `visible_when` inside the nested form is evaluated against the **nested** entity's own values.
  A condition cannot reference the parent form you opened it from.
- Nesting stops at one level: a relation field *inside* the inline modal offers link-existing only.

> **Changed:** `allow_create` and `create_form` on a form relation are no longer read — the rule
> above replaced them. Leaving them in your YAML is harmless (they are ignored), but you can delete
> them. If a `+ New` button disappeared after upgrading, the target type has no registered form.

### Reverse (incoming) Relations

#### How `direction` is resolved

`direction` may be omitted when the binding's entity type sits on exactly
**one** side of the relation — there is only one sensible reading, so rela
infers it:

- entity type is the relation's `from` → `outgoing`
- entity type is the relation's `to` → `incoming`

It must be written explicitly when the entity type is on **both** sides — a
self-referencing relation such as `depends-on` from `ticket` to `ticket`. There
`outgoing` and `incoming` are both valid and mean opposite things, so rela
refuses to guess and names the offending binding.

The same rule applies to **every** surface that takes a `direction:`:

| Surface | Anchored to |
| --- | --- |
| form relations (including wizard steps) | the form's `entity_type` |
| list columns and `filter_controls` | the list's `entity_type` |
| kanban `card.fields` and `filter_controls` | the kanban's `entity_type` (a card field's `property` with a `relation` names a property of the related type) |
| `caldav.dynamic.<name>` | the collection's `entity_type` (the **member**, not `driver_type` — the edge runs member→driver) |

> **Upgrading.** `direction` used to default to `outgoing` whenever it was
> absent, which silently bound the wrong side of a `to`-side relation. Run
> `rela migrate` to write explicit directions for the unambiguous bindings; it
> deliberately leaves self-referencing ones alone, and `rela validate` lists
> those for you to decide.

Relation types are directional in the schema: `implements` goes from `task` to `feature`.
Often you want to show the *inbound* side on the opposite entity's form — on the feature form,
"which tasks implement me?". Use `direction: incoming` to render a reverse widget:

```yaml
forms:
  feature:
    entity_type: feature
    relations:
      # Show tasks that implement this feature (incoming 'implements' edges).
      - relation: implements
        direction: incoming
        label: "Implemented by"
```

When `direction: incoming` is set:

- The widget reads edges via `GET /api/v1/{plural}/{id}/relations/{relType}?direction=incoming`.
- The target-type list comes from the relation's `from:`, not `to:`.
- Cardinality (single vs. multi) honors the relation's `max_incoming` instead of `max_outgoing`.
- Saving a new link writes the edge as `(peer) → {relType} → (current entity)`; the backend
  swaps from/to so the on-disk relation file stays canonical.
- On a `scope: content` relation from a faced type, each face of a peer is its own edge.
  The widget groups the edges per face, marks the ones you may not change with a lock, and
  offers one candidate per face you may write. A new link names that face (`POL-1@draft`).
  See [Content States](content-states.md#how-a-write-finds-its-face).
- Grouped responses from `GET /api/v1/{plural}/{id}/relations` surface incoming edges under
  the relation's `inverse:` name (see [schema.md](schema.md#inverse-relations)), e.g.
  `blocks` → `blockedBy`.

All form widgets (`select`, `multi-select`, `search`, `cards`) honor `direction: incoming`.

A form saves relation changes as a delta (`add` / `remove`), never as the full set. An edge
the form did not show, such as one from a face you cannot read, is never removed by a save.

**Label collision:** The widget's section heading defaults to `label || relation`. If you
put two widgets with the same relation and no `label:` next to each other (one outgoing, one
incoming), they'll both render as "blocks". Always set an explicit `label:` on reverse
widgets — e.g. `"Blocked by"`.

### Relation Properties

When a relation type has `properties` defined in the schema, the `cards` widget is automatically
used and you can configure which properties are editable in the form:

```yaml
relations:
  - relation: blocks
    direction: outgoing
    target_type: ticket
    label: "Blocks"
    # widget: cards  (auto-selected because 'blocks' has properties in schema)
    properties:
      - property: reason
        label: "Block Reason"
        widget: text
```

| Field      | Type   | Description                       |
| ---------- | ------ | --------------------------------- |
| `property` | string | Relation property name            |
| `label`    | string | Display label                     |
| `widget`   | string | Input widget (`text`, `textarea`) |
| `required` | bool   | Must be filled                    |

### Help Modal

Every form displays a help icon (?) next to the title. Clicking it opens a modal with
documentation for the entity type, pulled from the schema:

- **Entity description**: The `description` field from the entity definition (supports markdown)
- **Properties**: All properties with their types and descriptions
- **Outgoing relations**: Relations from this entity to others, with cardinality constraints
- **Incoming relations**: Relations from other entities to this one, with cardinality constraints

Relations with minimum cardinality >= 1 are marked as "required" in the help modal, indicating
that at least one relation of that type must be created.

To populate the help modal, add descriptions to your schema:

```yaml
entities:
  ticket:
    label: Ticket
    description: |
      A ticket represents a unit of work to be completed.

      Use tickets for:
      - Bug reports
      - Feature requests
      - Tasks and chores
    properties:
      title:
        type: string
        required: true
        description: "Brief summary of the ticket"
      priority:
        type: priority
        description: "How urgently this ticket needs attention"

relations:
  blocks:
    label: blocks
    description: "Indicates this ticket must be resolved before another can proceed"
    from: [ticket]
    to: [ticket]
    min_outgoing: 0
    max_outgoing: 10
```

### Multi-step (wizard) forms

A form can be split into ordered, titled **steps** instead of a single page.
The user moves next/back, per-step validation gates "Next", and steps or fields
can appear/disappear based on earlier answers. Wizard mode is opt-in: a form
declares `steps:` **instead of** top-level `fields:`/`relations:` (a form may
not set both).

```yaml
forms:
  new_processing_record:
    entity_type: processing-record
    title: "New processing record"
    steps:
      - title: "Controller"
        fields:
          - property: controller_name
          - property: has_processors
            widget: checkbox

      - title: "Processor"
        # This whole step is skipped unless the toggle is on.
        visible_when: "form.has_processors == true"
        fields:
          - property: processor_name
            # Required only while the step is shown.
            required_when: "form.has_processors == true"
        relations:
          - relation: processed-by
            target_type: organisation

      - title: "Publish"
        fields:
          - property: published
```

Each step takes a `title`, an optional `description`, an optional `details`
(longer help, collapsed; see [Help texts](#help-texts)), an optional
`visible_when` condition, and its own `fields:` / `relations:` (identical in
shape to a single-page form).

**Navigation and the URL.** The active step is encoded in the URL query as
`?step=N` (zero-based), so a refresh or a shared deep link returns to the same
step. An out-of-range or non-numeric `?step=` falls back to the first step.

**Validation.** "Next" validates only the current step's visible fields and
blocks progression while any are invalid. The final step's Submit re-validates
every visible step.

**Hidden branches are not saved on create.** If a step or field is hidden by a
`visible_when` that is false at submit time, its values are dropped from the
**created** entity — a branch the user revealed, filled, then abandoned never
persists.

**On edit, hiding does not delete.** A field that already had a stored value
keeps it when its branch hides, and gets it back when the branch is revealed.
Hiding is a presentation decision, not a delete. Use
[`clear_when_hidden`](#clear_when_hidden) to opt a field into clearing.

#### Condition expressions (`visible_when` / `required_when`)

`visible_when` (on a step, field, or relation) hides its target when the
expression is false. `required_when` (on a field) makes the field required only
when the expression is true. Both are boolean expressions evaluated in the
browser against the form's current values. The browser cannot read
relations, so `related(...)` is refused here at startup.

| Feature | Syntax |
| --- | --- |
| Reference a field | `form.<property>` (e.g. `form.status`) |
| String / number / boolean / nil literals | `'open'`, `3`, `true`, `false`, `nil` |
| Comparisons | `==` `!=` `<` `<=` `>` `>=`, regex `=~` |
| Boolean logic | `and`, `or`, `not`, parentheses |
| Choose a value | `c and x or y` (see below) |

Examples:

```yaml
visible_when: "form.kind == 'processor'"
visible_when: "form.country == 'US' or form.country == 'CA'"
required_when: "form.has_dpia != true"
visible_when: "form.q1 == 'no' or form.q2 == 'no'"   # WP248-style decision chain
```

Notes:

- Comparisons are **permissive**: a checkbox `true` matches both the boolean
  `true` and the string `'true'`; `form.count == 3` matches the number `3` or
  the string `'3'`.
- A condition may reference **any** earlier field; referencing a field the user
  hasn't reached yet simply reads as unset (`nil`).
- `and`/`or` return one of their operands, as in Lua, so they can choose a
  value: `(form.nick or 'anon') == 'anon'` is true when the nickname is unset.
  In the browser an empty string, `0`, `false` and a field that cannot be
  evaluated also count as unset here, so an empty field falls through to the
  next alternative. End a selection with a literal default (`or 'none'`):
  the browser recognizes a selection by its literal values.
- Conditions are a **UX affordance only** — the server re-validates every write
  regardless of what the wizard showed or hid. Do not rely on `required_when`
  as a server-side constraint.
- Bad conditions are caught by `rela validate`: a syntax error or a reference to
  a property that doesn't exist on the entity is reported at author time. (The
  check uses a slightly stricter grammar than the browser, so it may flag a few
  conditions the runtime would tolerate — treat every reported error as real.)

#### `clear_when_hidden`

Decides what happens to a field's **stored value** when its `visible_when` turns
false while editing. Per-field; the default keeps the value.

| Value | Behavior when the branch hides |
| --- | --- |
| `no` *(default)* | Keep the value. Hiding and revealing is lossless. |
| `yes` | Clear the value. |
| `confirm` | Ask first. On decline, the change that triggered the hide is abandoned too. |

```yaml
fields:
  - property: inkooproute
  - property: inschrijfdeadline
    visible_when: "form.inkooproute == 'aanbesteding'"
    # omit clear_when_hidden (or set `no`) to keep the date when the
    # branch hides; `yes` clears it; `confirm` asks first
```

Notes:

- Under the default, a hidden field's value is held client-side, so revealing
  the branch again restores it with no server round-trip — and the value was
  never deleted server-side, so it survives a reload too.
- This is per-**field** only. When a whole step hides, each of its fields
  honors its own setting.
- Setting it without a `visible_when` is a config error — it could never apply.
  A field on a conditional *step* is fine: the step can hide it.
- `confirm` is **not** simply `yes` with a prompt. Declining also abandons the
  edit that caused the hide, leaving the form exactly as it was — the dropdown
  snaps back. Nothing is written to the server either way until the user
  answers, so declining is a true no-op rather than an undo.
- `confirm` only prompts when something is at stake: a hidden field that is
  already empty is cleared without asking, so users are not trained to dismiss
  a dialog that never matters. One dialog names every affected field, rather
  than one dialog per field.
- Approving a `confirm` sends the triggering change and the clear in a **single**
  request, so the entity is never briefly left in a state the user did not
  approve.

## Flows

When the project has `flows.yaml`, the entity page of a subject shows a
Flows panel: its runs, why each waits, a form for the step and a diagram
with the current state. The sidebar gets **Flow tasks** and **Flow
runs**. Nothing in `app.yaml` configures them. See
[Flows](flows.md#doing-a-step).

## Channels

The `channels:` block says how the web app presents the messages of the
channel types in `realtime.yaml`: the order of the fields in the composer
and under a message, their labels, and their widgets. `realtime.yaml` stays
the source of the structure, such as property types and which properties
are required. This block only presents it, as `forms:` does for entities.

The block is optional. Without it, the composer lists the required
properties first and then the others by name, and labels each with the
property's `label` from `realtime.yaml`.

```yaml
channels:
  incident-room:                 # a channel type in realtime.yaml
    messages:
      status-update:             # a message type of that channel type
        fields:
          - property: summary
            label: What changed
            placeholder: One line
          - property: severity
            widget: select
            span: 6
      text:
        fields:
          - property: body
            label: Message
            widget: textarea
```

`fields` is a list, in the order the composer shows the fields. A property
you do not list follows the listed ones, required first and then by name.
Each entry takes these keys of a form field (see Field Options):

| Key | Meaning |
| --- | --- |
| `property` | A property of the message type. Required. |
| `label` | The label. Without it, the property's `label` in `realtime.yaml` is used. |
| `placeholder` | Placeholder text for an empty input. |
| `help` | Help text below the field. |
| `widget` | `text`, `textarea`, `number`, `checkbox`, `date`, `datetime` or `select`. It must suit the property type: `text` for `string`, `textarea` for `string` or `markdown`, `number` for `integer`, `checkbox` for `boolean`, `date` for `date`, `datetime` for `datetime`, and `select` for an enum. A `ref` property takes no widget; it always gets an entity picker. |
| `span` | Width on the 12-column grid, 1 to 12. Omit it for full width. |
| `hidden` | Leaves the field out of the composer. When the author edits a message, the field keeps its stored value. |

Labels are authored, never derived, as everywhere else in this file.

An edit sends every property of the message, not only the ones the
composer shows. A `hidden` field, or a value a trigger set, is sent back
as stored, so editing a message never erases it. A `ref` the author can no
longer read is left out of the edit, and the server keeps it as stored.

The server refuses the file when the block:

- names a channel type, message type or property that `realtime.yaml` does
  not declare;
- uses a form field key a composer has no behaviour for: `required`,
  `required_when`, `visible_when`, `transitions`, `default`,
  `keep_on_add_another` or `clear_when_hidden`. `required` comes from
  `realtime.yaml`;
- hides a required property, because the composer could then never send
  it;
- lists a property twice, or gives a widget that does not suit the
  property type;
- gives a message type a `display` other than `collapsed`, `hidden` or
  `cards`, a `cards:` block that does not fit (see
  [Options as cards](#options-as-cards)), or an `offer` other than `true`
  or `false`.

Without `realtime.yaml`, realtime is off and the block has no effect. The
server then logs a warning instead of refusing the file, so you can add the
block before you turn realtime on.

The two files are checked against each other whenever either changes. A
`app.yaml` reload that breaks the block is refused. After a
`realtime.yaml` reload, the server reads `app.yaml` from disk again
and checks it against the new file. If that check fails, the new
`realtime.yaml` is still applied, because realtime itself is valid, the
previous `app.yaml` keeps working, and open browsers get a
`config-error` event that names `app.yaml` and says `realtime.yaml`
was applied. `rela validate` and the Configure space run the same check.

The block is served in `GET /api/v1/_config` as `channels`, next to `forms`.
The structure the composer needs, such as property types and labels, comes
from `GET /api/v1/_schema/channels` (see the realtime guide). A page that
shows channels reads both again on a `refresh` event, so a change to
either file reaches it without a page reload.

### Options as cards

A message whose options are an object list (see the realtime guide) shows
its items as a bulleted list by default, one bullet per item with its set
fields as "label: value". `display: cards` shows each
item as a card instead, which suits options that each carry a title, pros
and cons:

```yaml
channels:
  room:
    messages:
      ask:
        display: cards
        cards:
          body: question
          items: options
          title: label
          plus: pros
          minus: cons
          badge: recommended
```

| Key | Meaning |
| --- | --- |
| `items` | The object-list property (`type: object, list: true`) whose items become cards. Required. |
| `body` | A `string` or `markdown` property shown above the cards. |
| `title` | A field of the items, shown as the card's heading. |
| `plus` | A field of the items, listed with "+". |
| `minus` | A field of the items, listed with "−". |
| `badge` | A `boolean` field of the items, shown as a tag with the field's label while it is true. |

The other fields of an item show under the lists as label and value;
dates are formatted, an enum shows its label, and a boolean shows yes or
no. On a question with `choices`, the choice buttons show under the
cards. `cards:` applies only with `display: cards`, and `display: cards`
needs `cards:` with `items`. Every name must be declared in
`realtime.yaml`: `items` on the message type, the others on its items.

### Quiet message types

Some message types are only for an agent or a script. An agent runner, for
example, posts `claim` and `resume` with a worktree path, and `progress`
with a status note, often many in a row. People do not need to read them
between the messages that ask for a decision. `display` on a message type
tones such a type down in the web app:

```yaml
channels:
  run:
    messages:
      claim:
        display: hidden
      resume:
        display: hidden
      progress:
        display: collapsed
        fields:
          - property: body
            label: Status
```

| Value | In the web app |
| --- | --- |
| `collapsed` | A run of these messages becomes one line, such as "3 messages: Progress". Click it to show the messages in place, below the line. Click it again to fold them. |
| `hidden` | The messages are not shown. |
| absent or empty | The messages are shown in full, as without the key. |

A run is a sequence of adjacent messages of quiet types, that is, types
with `collapsed` or `hidden`. A hidden message does not end a run, and it
stays hidden when you expand the run. Any other message ends a run. A
removed message between two messages of a run joins the run: it counts in
the line, and shows as a removed message when you expand the run. In a run
without a collapsed message, a removed message stays a row of its own.

A session notice, such as "Session moved from Planning to Implementing",
joins a run in the same way when two things hold:

- the session moved into a state with `status: working`;
- the notice stands between two messages of the run. A hidden message
  counts as a message of the run here.

The line then also counts the session steps, that is, the moves and
re-entries, such as "5 messages, 2 session steps: Progress". It shows them
in order when you expand the run. An agent that reports progress and
moves through working states gets one line, not one line per state.

A move into a state that waits for someone, or into a final state, ends
the run and stays in view. So does a move into a state the configuration
no longer has. A move right after a message that is shown in full, for
example after your own decision, stays in view as well, and so does a
move at the end of a run. In a run without a collapsed message, the
notices stay rows of their own.

When a channel type has a quiet type, the channel header shows a **Show
all messages** button. Press it to show every message in full; press it
again to go back. The web app does not remember it: each time you open a
channel, quiet types are quiet again.

Some messages of a quiet type are always shown in full, so that you never
miss something you must act on or asked for:

- the message that moved the session, when it carries the decision
  buttons. In a state with `status: working`, the decision buttons of a
  quiet message show in the session header instead, so the message stays
  in its run;
- a question with choice buttons;
- a message with an action you may run, such as **Record as decision**;
- a message a reply quotes, after you click the quote. If it is folded,
  its run expands.

Such a message stays shown until you leave the channel, also after you
decide or answer.

A screen reader announces a new message only when it is shown in full. A
new message that is hidden or folded is not announced. When it is shown in
full later, because its choice buttons or decision buttons arrive, it is
announced then. A session notice is the exception: a move is always
announced, also when it joins a run, because the session header does not
announce it. A notice is announced once, also when it first shows in full
and joins a run when the next message arrives. An ephemeral signal
of a quiet type, `collapsed` or `hidden`, is not shown in the signal area
until you press **Show all messages**. When every loaded message is
hidden, the log says so, and points to **Show all messages**.

Use `display` only on message types that people cannot post and that do
not mention or reply to people. A person who posts a message of a hidden
type does not see it either.

`display: hidden` on a message type is not the same as `hidden: true` on a
field. A hidden field is left out of the composer. A hidden message type is
still sent to the browser, and **Show all messages** shows it.

`display` is a display option, not access control. Everyone who may read
the channel can still read every message: through the HTTP API, over MCP
with `read_channel`, with `rela channel read`, and in the web app with
**Show all messages**. To keep messages from a person, use the channel's
`read` rule in `realtime.yaml`.

`display` does not change unread counts. The server decides what counts
from `realtime.yaml`, so pair each quiet type with `unread: false` there.
Then the badge agrees with what you see: a channel does not show
"5 unread" when you see one folded line.

```yaml
# realtime.yaml
channel_types:
  run:
    message_types:
      progress:
        properties: { body: { type: markdown } }
        post: [member]
        unread: false
```

When a type is `hidden` here but still counts as unread in
`realtime.yaml`, rela warns at load, on a reload of either file and in
`rela validate`. The warning names the type; it does not stop the app.

A mention or reply in a quiet message still shows in the inbox. Clicking
it opens the channel at that message and shows it in full, also when its
type is `hidden` or `collapsed`.

### Types that people do not post

Some message types are posted only by an agent or an integration, such as a
`pr-event` that a pull request watcher posts, or a `sized` move that a
sizing agent posts. When people and agents share a role, the web app offers
these types to people too: in the composer's type list, and, for a type
that moves the session, as a decision button. `offer: false` on a message
type says that people do not post it in the web app:

```yaml
channels:
  task:
    messages:
      pr-event:
        offer: false
      sized:
        offer: false
```

For such a type, the web app:

- leaves it out of the composer's type list;
- shows no decision button for it, the button rela adds for each type that
  moves the session out of the current state;
- shows Reply only when a type that the composer offers can reply. When the
  composer would offer no type at all, it is not shown.

The rest stays as it was:

- the messages of the type show in the channel as usual. Add
  `display: collapsed` or `display: hidden` to tone them down as well;
- the type can still be posted through the HTTP API, over MCP with
  `post_message`, and with `rela channel post`;
- a preset button, declared with `button:` on a transition in
  `realtime.yaml`, still shows. rela warns at load when a type with
  `offer: false` has one, because the two settings disagree about whether
  people post the type. Remove the preset or the `offer: false`, whichever
  is wrong;
- a button with `compose: true`, or an **Other** answer to a question,
  still opens the composer with the type it names. When the message is
  posted or the reply is cancelled, the composer goes back to its usual
  types;
- you can still edit a message of the type that you posted.

A session state that waits for a person should leave that person a way
forward. If every transition out of it has `offer: false`, the person sees
no decision for it.

`offer: false` is a display option, not access control. A person who may
post the type can still post it through the API. To stop a role from
posting a type, leave the role out of the type's `post` rule in
`realtime.yaml`.

### Compact session header

A channel type with a session shows a header with every state of the
session. With many states, the list wraps over several rows. `display:
compact` on the session folds the header to the states that matter now:

```yaml
channels:
  run:
    session:
      display: compact
```

| Value | In the web app |
| --- | --- |
| `compact` | The header shows the state the session came from, the current state and the states it can move to next. **Show all states** unfolds the full list. |
| absent or empty | The header shows the full list. On a narrow panel it folds to one line, as described in the realtime guide. |

In a compact header:

- The previous state is the state the session was in before it entered the
  current one. A move into the same state again keeps it. A session that
  has not left its first state has none, and neither has a session that
  last moved before this release.
- The next states are the states a transition out of the current state
  leads to. They have a dotted outline, as in the full list. In a loop, such
  as a review that can send the work back to drafting, the same state can be
  both the previous state and a next state.
- The current state keeps its tags, such as **Input required**, or its
  outcome when the session has ended. An ended or paused session shows no
  next states.
- When the session is loading or stranded, the header shows the one-line
  summary instead, such as "Stranded · triage".
- **Show all states** unfolds the full list below and hides the short one.
  Press it again to fold the list. The web app does not remember it.
- On a narrow panel the compact header folds to one line, as the header
  does without the key.

A screen reader hears the short list as "Session steps", with each state
named as the previous, current or next state.

The server refuses `session.display` with any value other than `compact`,
and any other key under `session`. A channel type without a session gets a
warning, because the key has no effect there.

### Channel placement

On an entity page the channels come last, after the view sections, the
documents, the "Mentioned by" list and the comments. On an entity with many
relations that is far down the page. `placement: above_relations` moves a
channel type up, so a session that waits on the reader is in view:

```yaml
channels:
  run:
    placement: above_relations
```

| Value | On the entity page |
| --- | --- |
| `above_relations` | The channel type sits directly before the first view section whose `source` is not `entry`. In a generated view that is after the properties and the body, before the first relation section. |
| absent or empty | The channel type sits in the channels block at the end of the page. |

- Channel types with the same placement share one block. When the
  channel types attached to the entity type fall in both blocks, a block
  with one channel type is headed with that type's label; otherwise the
  heading is **Channels**. This follows the configuration, not what the
  reader may read.
- In a view of your own, the block goes before the first section that does
  not show the entry itself, wherever that is. When every section shows the
  entry, the block comes after the last section.
- The placement applies on the entity page and in the detail panel, the
  sidebar and the calendar preview.
- Remove the key to put a channel type back at the end of the page.

The server refuses any other value.

### Unread messages

The channel list on an entity page shows a badge on each channel with
unread messages. The badge gives their number, or "99+" above 99. A screen
reader reads it as, for example, "3 unread". A channel you never opened or
posted in has no badge.

Opening a channel marks it read up to its newest message, while the
browser tab is visible. Newer messages that arrive while the channel is
open are marked read too. A hidden tab marks nothing until you return to
it. A failed mark is not shown to you. The realtime guide describes read
markers and which messages count as unread.

### Mentions in messages

A message can mention a person or an agent with a code span, such as
`` `USR-7` `` or `` `integration:triage-bot` ``. The app shows each
mention the server lists for the message as a chip:

- A person you may read becomes a link to their entity. The link shows the
  title the server sends, and the id as a tooltip.
- A job identity or a login becomes a chip with its text.
- A person you cannot read stays plain code.

A code span inside a link or a code block stays as it is. The composer has
no `@` picker yet, so type the mention as a code span. The realtime guide
describes which form names a person in your project.

### Inbox

When `realtime.yaml` declares at least one channel type, the sidebar shows
an **Inbox** item under **Search**. It opens the inbox page, which lists
what needs you across all entities:

- **Waiting on you**: the sessions that wait on a role you hold, oldest
  wait first. Each row shows the entity, the channel, the session's state
  and since when it waits, and the message that moved the session there
  with its decisions (see [Answering from the inbox](#answering-from-the-inbox)).
- **Mentions and replies**: the unread messages that mention you or reply
  to one of yours, newest first. The row shows the author and the time,
  not the message text.
- **Unread channels**: the channels you opened or posted in that have new
  messages, newest activity first.

The page shows the first 50 waiting sessions. With more, it says, for
example, "Showing 50 of 120".

The Inbox item has a badge:

| You have | The badge shows |
| --- | --- |
| Sessions that wait on you | The number of waiting sessions plus mentions and replies, in the warning colour |
| Only mentions or replies | Their number |
| Only unread channels | A dot without a number |
| Nothing | No badge |

The badge and the page update without a reload, within about 2 seconds
of a change in the server, or 4 seconds when channels are stored in files. A post made outside the web app, for example
with `rela channel post` or an agent over stdio `rela mcp`, can take up to
15 seconds to show. When realtime is off, or you are not signed in as a
person, the item is not shown.

Click a row to open its channel on the entity page. This works for closed
and archived channels too: the channel list then switches to **All**
channels. The link adds `?channel=<type>` or `?channel=<type>/<name>` to
the entity page, so you can bookmark or share it. A mention or reply row
also adds `&seq=<n>`: the page then scrolls to that message, shows it in
full even when its type is quiet, and focuses it. This happens once; the
address then drops `seq`, so clicking the same row again works. A message
that is not in the channel's loaded pages within ten older pages is not
shown, and nothing is reported.

#### Answering from the inbox

A waiting row shows the message that moved the session into its state,
such as an agent's question or a plan, with the same decision buttons and
choices as on the entity page. You can answer without opening the entity:

- A one-click decision, such as **Approve plan**, posts at once. A
  decision marked `confirm` asks first.
- A question with options shows one button per option. Click one to post
  it as the answer. Options show only while nobody has replied to the
  question.
- A decision that needs a form, such as **Revise plan**, and **Other
  answer** open the channel in a drawer, with the composer ready for that
  decision. Sending it closes the drawer.

After an answer, the row leaves the inbox and focus moves to the next
row. When the session moved on in the meantime, the page says so and
reloads the inbox; nothing is posted.

When messages followed the waiting message, the row says how many, for
example "3 newer messages". Read them in the drawer before you decide.
The buttons stay on the row. As on the entity page, each decision shows
once: on the waiting message, or below the row when the row shows no
message that moved the session.

The row shows only the decisions you may take, as on the entity page. A
row whose session never moved, or that moved by a timer, shows no
message. Sessions that moved before this release show their message
again after their next move.

**Mark read** on an unread channel marks the channel read up to its
newest message. On a mention or reply it marks the channel read up to
that message, so earlier messages in that channel are marked read too. If
you never opened that channel, this starts tracking it, so later messages
show it under **Unread channels**.

#### Tab title and browser notifications

While you have mentions, replies or sessions that wait on you, the tab
title starts with their number, for example "(3) Support Tickets". Unread
channels are not counted.

You can also get a browser notification for each new entry. Turn on
**Browser notifications** on the Settings page. The browser then asks for
permission. The choice is kept in that browser, per project and per
person, and is off until you turn it on. Two boxes choose what notifies:
**Mentions and replies**, and **Sessions waiting on me**.

A notification:

- shows only what the inbox page shows you: who mentioned you, or the
  session's state, and the entity's type and title. It never shows the
  message text.
- comes from one tab, however many tabs of the project you have open.
- does not show while a tab of the project has focus. The entry is then
  counted as seen.
- shows once per entry. A session that waits on you again after it moved
  on notifies again. Entries already in the inbox when you turn
  notifications on do not notify.
- opens the entry, as a click on its inbox row does.

When more than five entries arrive at once, five notify and one more
notification counts the rest. When the browser blocks notifications, or
cannot show them, the Settings page says so. The desktop app does not
offer this setting yet.

## Lists

Lists display entities in a sortable, filterable table with optional create/edit actions.

### Basic List

```yaml
lists:
  all_tickets:
    entity_type: ticket
    title: "All Tickets"
    description: "View all tickets"

    columns:
      - property: title
        label: "Title"
        sortable: true
        link: detail
      - property: status
        label: "Status"
        sortable: true
      - property: priority
        label: "Priority"
        sortable: true

    sort:
      - property: priority
        direction: asc

    create_form: create_ticket
    edit_form: edit_ticket
    page_size: 25
```

> **Where does a click on a row go?** To the entity's page,
> `/entity/<type>/<id>`. It shows the [view](#views) whose `entry.type` is
> the row's type, or a generated default view. The `detail_view` key, on a
> list or under `entity_views:`, is removed: the `views-by-entity-type`
> migration strips it when the config loads, so it has no effect.

### List Fields

| Field             | Type   | Description                                                 |
| ----------------- | ------ | ----------------------------------------------------------- |
| `entity_type`     | string | Entity type to list                                         |
| `entity_types`    | list   | Several entity types to list together, instead of `entity_type`. See [Lists with several types](#lists-with-several-types) |
| `create_forms`    | map    | Create form per type, for a list with `entity_types`        |
| `title`           | string | List heading                                                |
| `header`          | string | Markdown rendered above the list (info/help; see below)     |
| `footer`          | string | Markdown rendered below the list                            |
| `description`     | string | Fallback for `header`; used only when `header` is unset      |
| `empty_message`   | string | Text an empty list shows instead of "No People found." (the type's `label_plural`) |
| `columns`         | list   | Column definitions                                          |
| `sort`            | object | Default sort order                                          |
| `filters`         | list   | Static filters (always applied)                             |
| `condition`       | string | Predicate expression ANDed with `filters` — for `or`, grouping and date arithmetic. See [Conditions](#conditions-condition) |
| `filter_controls` | list   | Interactive filter controls shown to the user               |
| `query_scope`     | string | Named query scope from the entity type's `query_scopes:`; `all` withdraws the type's `default` (see below) |
| `create_form`     | string | Form name for the "New" button                              |
| `create_world`    | string | World the "New" button opens its form in, when a new entity belongs in another world than the list shows |
| `edit_form`       | string | Form name for the row edit action                           |
| `page_size`       | int    | Rows per page (default: 25)                                 |
| `actions`         | list   | Action IDs available as keyboard shortcuts on selected rows |
| `toolbar_actions` | list   | Action IDs shown as buttons next to "New"; they run without a selected row (see [Buttons on a list](#buttons-on-a-list-toolbar_actions)) |
| `assign`          | object | Values and relations an item gets when it enters the list (see [Moving items into a list](#moving-items-into-a-list-assign)) |
| `export_render`   | string | Lua script under `scripts/` that renders this list for export instead of the built-in column table (see View Export & Transforms) |

#### Header and footer info regions

`header` and `footer` add admin-authored context to a list — a short
description, links to relevant guides, or a process note. Both accept Markdown
(GFM: headings, lists, links, emphasis, tables) and render as sanitized HTML
above and below the list respectively. Content is authored in `app.yaml`
only; there is no in-app editor.

```yaml
lists:
  risicoregister:
    entity_type: risico
    title: "Risicoregister"
    header: |
      This register is **ISO 27001** scope. See the
      [scoring guide](/entity/guide-risk-scoring) for how KANS and IMPACT map to
      a level. New risks are reviewed weekly.
    footer: |
      _Questions? Contact the security officer._
    columns:
      - property: title
        sortable: true
```

Notes:

- Output is sanitized (DOMPurify), so raw HTML/scripts in the config cannot
  inject executable markup.
- Use standard Markdown links (`[text](/entity/ID)`) to point at other entities.
- `description` is a fallback for the top region: it was previously unused, so a
  config that already sets it now renders a header without a rewrite. When both
  `header` and `description` are set, `header` wins.

### Column Options

A column shows a property value, the comma-separated titles of an entity's related entities,
the face each row was served in, or a busy indicator. Set exactly one of `property`, `relation`,
`face` or `busy`.

| Field       | Type   | Description                                                                 |
| ----------- | ------ | --------------------------------------------------------------------------- |
| `property`  | string | Property name to display                                                    |
| `relation`  | string | Relation type whose targets are shown comma-separated                       |
| `direction` | string | Relation columns only: `"outgoing"` or `"incoming"`; inferred when omitted   |
| `face`      | bool   | Shows the label of the face each row was served in; faced types only        |
| `busy`      | string | Channel type; shows a busy indicator while a channel of this type on the row is in a working state; lists only |
| `widget`    | string | `toggle` or `switch`: the user flips the property in place; lists only; see [Toggle columns](#toggle-columns) |
| `on`, `off`, `other` | string | The values a toggle writes, and how a row with another value shows; see [Toggle columns](#toggle-columns) |
| `primary`   | bool   | Keeps or drops the column on a narrow list, as on a phone; on a table section, `false` drops it from a stacked row; see [Columns on a phone](#columns-on-a-phone) |
| `label`     | string | Column header (defaults to the schema label, then the property / relation name, `Face` or `Busy`) |
| `sortable`  | bool   | Column can be sorted by clicking the header                                 |
| `link`      | string | `detail` links the cell to the entity's detail page; `document/<name>` to a document |

An unset column `label` shows the label the schema gives the property, or the relation's
label (its inverse label on an incoming column). Forms use the same schema label, so set a
label in `schema.yaml` once instead of repeating it on every list and view.

The row's title is the column with `link:`, or the first column when no column
has one. A click anywhere on the row opens the entity. The title shows in the
link colour when the row links to an entity, as links do elsewhere in the app,
also when its column has no `link:`.

**Face column example** — on a list of a type with `concept` and `vastgesteld` faces, show
which one the world serves for each row:

```yaml
columns:
  - property: titel
  - face: true
    label: Status
```

The cell holds the face's `label:` from `schema.yaml`, or its name when it has none. Under the
default world a row has no face, so the cell is empty.

**Reverse relation column example** — on a feature list, show which tasks implement each row:

```yaml
columns:
  - property: title
    link: detail
  - relation: implements
    direction: incoming
    label: "Implemented by"
```

#### Busy column example

A `busy` column shows when someone, such as an agent, works on the row's
entity now. It names a channel type from `realtime.yaml`, as a
[busy card field](#busy-cards) does on a board:

```yaml
lists:
  tickets:
    entity_type: ticket
    columns:
      - property: title
        link: detail
      - property: status
      - busy: run
        label: Agent
```

The cell shows the same indicator as a busy card: pulsing dots, the state's
label and the time in that state, such as "Planning · 3h", and "+1" when
more channels are busy. A row that is not busy has an empty cell. The
header is the column's `label`, or "Busy" when it has none. The column
stays visible when the list is narrow, as on a phone. A list export leaves
the column out, because busy state is live and differs per reader.

| Rule | Why |
| --- | --- |
| At most one `busy` column per list | The list asks for one channel type. |
| Not the first column | The first column is the row title and link. |
| `busy` stands alone: only `label` may be set beside it | It shows a channel, not a value. |
| Not sortable | Sorting by busy state would read every channel before paging. |
| The channel type exists, has a session with a `working` state and attaches to the list's entity type | Otherwise no row could be busy. |
| Lists only | On a dashboard card or a view section column it is a config error. |

These rules are checked by `rela validate`, when the server starts, when
`app.yaml` is reloaded and when you save in Configure. With realtime
off the column loads with a warning and shows nothing. See the busy
indicator section of the realtime guide for when it updates.

#### Columns on a phone

A list narrower than its columns, as on a phone, keeps only some of them.
The first column, the row title, always stays. By default an enum column
(such as a status), a face column and a busy column stay as well, and the
other columns are dropped. A kept column has the same width in every row,
also where its value is empty, so the columns line up down the list. The
title keeps a readable width: when it and the kept columns do not fit on one
line, the kept columns move to a line of their own under the title.

A list switches to this layout below 640 pixels. Wider, it shows every
column with its header. Each column has a preferred width that suits its
property type, and the columns and the title shrink together to fit the
page before the list scrolls sideways.

Set `primary:` on a list column to choose for yourself. `primary: true`
keeps the column; `primary: false` drops it, also when it is an enum. A
column without `primary:` follows the default.

```yaml
lists:
  invoices:
    entity_type: invoice
    columns:
      - property: number
        link: detail
      - property: status
        primary: false   # dropped on a phone
      - property: total
        primary: true    # kept on a phone
      - property: pdf_url
        primary: true
```

A `display: table` section of a view takes `primary:` too. It does not drop
columns by default: see [Table sections on a phone](#table-sections-on-a-phone).
On a dashboard card, and on a view section that is not `display: table`,
`primary:` is a config error, because those surfaces do not drop columns.

### Toggle columns

A list column with `widget: toggle` shows a checkbox, and `widget: switch` a
switch. A click writes the property at once, so a to-do list can tick items
off without opening them.

```yaml
columns:
  - property: title
  - property: status
    widget: toggle
    on: done          # written when the box is checked
    off: open         # written when it is cleared
    other: disabled   # a row with another value: disabled, hidden or on
  - property: flagged # a boolean takes no on or off
    widget: switch
```

- The property is a boolean or an enum. A boolean writes `true` and `false`.
  An enum names the two values in `on` and `off`.
- When the enum has other values, `other:` is required, or the configuration
  fails to load. `disabled` shows a locked, empty box. `hidden` shows nothing.
  `on` shows a checked box, and a click on it writes `off`.
- A click is a normal save. The field permission, transition guards and
  triggers apply. The control is disabled on a row whose reader may not
  write the property or move it to the target value, and hidden when the
  reader may not see the property.
- The list reads again after a click, because a trigger may change more of
  the row, or the row may leave the list.
- Only list columns take `widget:`, and never the first column, which is the
  row title.

### Static Filters

Apply filters that are always active (the user cannot remove them):

```yaml
filters:
  - property: status
    operator: "="
    value: open
```

| Field      | Type   | Description                              |
| ---------- | ------ | ---------------------------------------- |
| `property` | string | Property to filter on                    |
| `operator` | string | See operators below                      |
| `value`    | string | Value to compare against                 |

**Operators:**

| Operator   | Type support              | Behavior                                              |
| ---------- | ------------------------- | ----------------------------------------------------- |
| `=` / `==` | string, enum              | Exact match                                           |
| `!=`       | string, enum              | Not equal; supports comma-separated values (NOT IN)   |
| `~`        | string                    | Substring match (case-insensitive)                    |
| `<`, `<=`  | date, number              | Less than / less than or equal                        |
| `>`, `>=`  | date, number              | Greater than / greater than or equal                  |
| `in`       | string, enum              | Comma-separated list; matches any                     |

The ordering operators (`<`, `<=`, `>`, `>=`) compare with type-aware
parsing: dates are tried first (`YYYY-MM-DD`), then numbers, then string
comparison. If one side parses as a date or number and the other doesn't,
the comparison is **rejected** (the entity is excluded) — there is no
silent lexicographic fallback.

**Variable substitution in filter values:**

Filter values starting with `$` are reserved for variables. The following
variables are supported:

| Variable                  | Resolves to                                         |
| ------------------------- | --------------------------------------------------- |
| `$today`                  | Today's date in `YYYY-MM-DD` (UTC)                  |
| `$today+7d`, `$today-2w`  | Today's date moved by whole days (`d`) or weeks (`w`) |
| `$tomorrow`               | `$today+1d`                                         |
| `$yesterday`              | `$today-1d`                                         |
| `$now`                    | The current time, such as `2026-11-16T10:00:00Z`    |
| `$user`                   | The id of the user who requests the list            |

Date variables are evaluated in **UTC** for predictability across server
timezones. One request reads the clock once, so every `$today` and `$now` in
it, and every `today()` and `now()` in a `condition:`, has the same value. The
variables work everywhere a filter string is read: list and kanban `filters:`,
the `?q=` search syntax (`prop:due<$today`, also in dashboard `query:` cards
and nav scopes), view and traverse `where:`, feeds, the gantt, CalDAV, mail
templates and Lua `rela.list_entities`. `$now` takes no offset; use
`$today+1d` for a day boundary. In a URL, write `+` as `%2B`
(`$today%2B7d`), because a bare `+` decodes to a space. `$user` is resolved for each user, so one list or board shows each
user their own rows. This holds for its sidebar counts and for the rows a
command on the list receives. When the user cannot be identified, `$user`
matches no user's rows. `$user` works in property filters; a relation
filter does not resolve it.

Variables work in single-value operators and in comma-separated lists (`in`,
`!=`):

```yaml
filters:
  # Show overdue tasks: due before today
  - property: due_date
    operator: "<"
    value: $today

  # Due within the next week
  - property: due_date
    operator: "<="
    value: $today+7d

  # Multiple variable tokens in a list
  - property: due_date
    operator: in
    value: "$yesterday,$today,$tomorrow"

  # Tasks assigned to whoever looks at the list
  - property: assignee
    operator: "="
    value: $user
```

To filter for a literal value that starts with `$`, you currently cannot
escape it — choose property values that don't start with `$`.

### Conditions (`condition:`)

`filters:` entries are always ANDed, so they can only express a plain
conjunction. When the membership rule needs **or**, grouping, negation of a
compound, or date arithmetic, use `condition:` — a predicate expression
evaluated per row and ANDed with `filters:`.

```yaml
lists:
  actieve_taken:
    entity_type: taak
    condition: >-
      entity.status ~= 'gereed'
      or (entity.afgerond_op ~= nil
          and days_between(today(), entity.afgerond_op) <= 2)
```

That rule — "every task that is not finished, plus ones finished in the last
two days" — is a disjunction, and cannot be written as `filters:` at all. A
filter on `afgerond_op` would also apply to the unfinished tasks and hide them.

It is operator config: the expression is never accepted from a request, so a
caller can only select among views you have declared.

A condition may use `related(...)` to filter on related entities, for example
`related(entity, 'implementedBy', { status = 'open' })`. It answers each
traversal once per page, and only entities the reader may see count. See
[Where `related(...)` works](schema.md#where-related-works).

A board takes `condition:` the same way. The board names itself with
`?kanban_id=<id>` on its read, and the server applies the condition as it does
for a list. A read may name a list or a board, not both. For example, a board
of the tasks due today or earlier that are not done:

```yaml
kanbans:
  today:
    entity_type: task
    column_property: status
    condition: "entity.due ~= nil and days_between(today(), entity.due) >= 0 and entity.status ~= 'done'"
    card:
      title: title
```

**`rela validate` refuses a condition that does not compile**, naming the view
and the offending attribute:

```text
view condition errors:
  lists["actieve_taken"]: condition does not compile against entity type
  "taak": predicate: compile error at line 1: unknown attribute "staus" on record
```

(One line in the real output; wrapped here to fit.)

The server does not check this before it starts. At startup and after each
reload of `app.yaml` it logs the problem, and that list or kanban answers with
an error (HTTP 500) until the condition is fixed. It never falls back to showing
every row. Other lists keep their conditions. Run `rela validate` before you
deploy a change.

#### It is a different language from `filters:`

`condition:` is a Lua expression subset (the same language as a trigger's
`when:` and next-action `condition:` — see
[schema.md](schema.md)). `filters:` is the filter DSL. They sit next to
each other in the same block and **three differences will bite you**:

| | `filters:` | `condition:` |
|---|---|---|
| not-equal | `!=` | **`~=`** (`!=` is a parse error) |
| unset property, not-equal | **excluded** | **included** |
| value quoting | bare | `'single quotes'` |

The first is caught at startup. The second is not, so read it carefully:

```yaml
filters:
  - property: status
    operator: "!="        # a task with NO status is HIDDEN
    value: gereed
condition: "entity.status ~= 'gereed'"   # a task with NO status is SHOWN
```

Both are correct for their own language. A filter names a population, and a
task with no status is not in the "status is something other than gereed"
population. The expression language follows Lua, where `nil` equals nothing,
so `nil ~= 'gereed'` is true.

#### `days_between` argument order

`days_between(a, b)` counts days **from b to a**. So an *age* is:

```lua
days_between(today(), entity.afgerond_op)    -- 3 = finished three days ago
```

Writing the arguments the other way round is the trap, because it produces no
error:

```lua
days_between(entity.afgerond_op, today()) <= 2   -- WRONG: matches everything
```

For a past date that yields a **negative** number, and `-10 <= 2` is true — so
every old row matches and the filter appears to do nothing.

#### An unset property is an error, not `false`

A date function applied to a property that is not set raises an evaluation
error, which fails the request rather than silently dropping the row. Guard it:

```lua
entity.afgerond_op ~= nil and days_between(today(), entity.afgerond_op) <= 2
```

The `and` short-circuits, so the guard is enough. Note the shorthand
`entity.afgerond_op and …` does **not** compile — the language requires a
boolean on the left of `and`.

The same holds for a plain comparison. `entity.due < today()` on a row with
no `due` is an error, so write:

```lua
entity.due ~= nil and entity.due < today()
```

An ordered comparison on a string or integer property is the exception: on a
row where the property is not set, or does not hold a string or an integer, it
is `false`, and `not (...)` around it is `true`. The store answers such a
condition in its query and reads the property the same way. The sqlite backend
does not answer an ordered comparison on an integer property in its query. It
checks the condition against every entity of the type, with the same result.

#### Dates, times and the current day

`today()` is the current day in UTC, at 00:00:00. `now()` is the current
time in UTC, in whole seconds. One request reads the clock once, so every
`today()` and `now()` in it agrees, also across the rows of a page.

A date-only value compares as 00:00:00 UTC of its day, so a `date` and a
`datetime` can be compared directly:

| Condition | Meaning |
| --- | --- |
| `entity.due < today()` | `due` (a date) is before today: overdue |
| `entity.valid_until < now()` | `valid_until` (a datetime) has passed |
| `entity.valid_until >= today()` | `valid_until` is today or later, at any time of day |
| `entity.due < now()` | true from the start of the due day |
| `days_between(today(), entity.seen_at) == 0` | `seen_at` (a datetime) is on today's UTC date |
| `entity.due <= date_add(today(), 7, 'day')` | due within the next seven days, or overdue |

Day boundaries are UTC, whatever the server's own time zone. The same rule
holds in every place that filters at read time: list `condition:` and
`where:`, query scopes, dashboard `query:` cards, search filters, feeds,
scheduler `for_each`, validation `where:`, and the CLI `--filter` and
`--where` flags.

#### Available functions

`today()`, `now()`, `days_between()`, `date_add()`, `rrule_next()`, `match()`,
`regex()`, `contains()`, `len()`. Signatures are in
[schema.md](schema.md).

A condition is evaluated for the signed-in principal, so it may also use
`current_user.id`, `is_current_user(entity.owner)` and
`has_current_user(entity.watchers)` — useful for "assigned to me or
unassigned", which is likewise a disjunction:

```yaml
condition: "is_current_user(entity.assignee) or entity.assignee == nil"
```

When the owner is a relation rather than a property, use `related()` with the
relation's inverse id, as described under
[Scoping by a relation](schema.md#scoping-by-a-relation-related):

```yaml
condition: "related(entity, 'heeft_verantwoordelijke', { id = current_user.id })"
```

A condition never widens a view: it is applied on top of the ACL, so it can
only remove rows the principal could already see.

### Query Scopes

A static filter is a conjunction: every entry must match. When the membership
rule needs an OR, a negation, or a comparison against today's date, declare a
**query scope** on the entity type in `schema.yaml` and name it here:

```yaml
lists:
  archief:
    entity_type: taak
    query_scope: archief
  alles:
    entity_type: taak
    query_scope: all        # withdraw the type's default
  open_werk:
    entity_type: taak       # no query_scope: the type's `default` applies
```

The scopes themselves are declared per entity type — see
[Query Scopes](schema.md#query-scopes) in the Schema Reference for the
expression language, the implicit `all`, and the rules about identity. Three
things matter from this side:

- **A type's `default` scope applies to a view that names no scope.** This is
  the point of declaring one: a rule like "hide archived tasks" is written
  once and every list and board of that type inherits it.
- **`query_scope: all` withdraws it**, and always resolves — even for a type
  that declares no scopes at all.
- **A name the type does not declare refuses at config load**, listing the
  names it does declare. There is no fallback to unfiltered.

Scopes and static filters compose: both narrow, and both apply. A scope is the
right place for a rule that belongs to the domain ("a task is active until it
is done"), a static filter for one that belongs to the screen ("this board is
for the infra team").

**A query scope is not access control.** It decides what a screen shows, not
what a principal may read — anyone who can call the API can ask for
`query_scope: all`. Use `scope_grants:` in `acl.yaml` to restrict what a role
can see.

#### Selecting a scope over the API

The list API takes `?query_scope=<name>`, the same shape as `?world=`:

```http
GET /api/v1/taken?query_scope=archief
GET /api/v1/taken?query_scope=all
```

Omitting the parameter applies the entity type's `default` scope, if it
declares one. A name the type does not declare is a `400` naming the scope, for
the same reason an undeclared world is: scope names are configuration in your
repository, not secrets. Repeating the parameter
(`?query_scope=all&query_scope=archief`) is also refused rather than silently
taking the first, since the request asked two different things.

#### Grouped reads over the API

A board needs the count and the first rows of every column and swimlane. The
list API answers that in one request with `group_by`:

```http
GET /api/v1/tickets?group_by=status&per_group=10
GET /api/v1/tickets?group_by=status,priority&per_group=0
```

- `group_by` names one to three properties, separated by commas. Each must be
  a declared, string-shaped property of the type. A roll-up is refused.
  Instead, `group_by` can name one single-valued outgoing relation
  (`max_outgoing: 1`) on its own, as a `columns_from` board does: the key is
  the id of the target a row links to, or null when it links to none or to
  one you cannot read.
- `summary=count,sum:points` adds a `summaries` list to each group, with the
  functions of a board's `column_summary:`. A summary covers every row of the
  group, not only the returned ones. A value hidden from you is left out, and
  the summary then says `partial: true`. At most 8 summaries, each once.
- `per_group` is how many rows each group returns, from 0 to 100. The default
  is 25. Use 0 to get the counts only.
- `page` and `per_page` are refused. To page inside one group, filter on its
  key instead, for example `?filter[status]=open&page=2`.
- Filters, search, `query_scope` and `sort` apply as on a normal list.

Groups come in the property's order: declared enum values first, other values
after them, and rows without the property last. At most 200 groups are
returned. The response lists the rows of every group in `data` and describes
the groups in `meta`. When `groups_truncated` is true, `meta.total` counts only
the returned groups:

```json
"meta": {
  "groups": [
    {"key": {"status": "open"}, "total": 42, "ids": ["TKT-1", "TKT-2"]},
    {"key": {"status": null}, "total": 3, "ids": ["TKT-9"]}
  ],
  "groups_truncated": false
}
```

A `null` key value is the group of rows without the property. Counts include
only rows the caller may read. A `group_by` property that is hidden from the
caller on any row is a `400`, like a filter on that property.

### Filter Controls

Interactive filters, opened from a **Filters** drop-down in the page header. The
button shows how many filters are active. Lists and boards also have a search
box and a **Sort** menu (a property and a direction) beside it. On a phone the
search box, **Sort** and **Filters** share a row below the page title. A control
filters on either a **property** or a **relation** (set exactly one):

```yaml
filter_controls:
  - property: status
    widget: multi-select
  - property: priority
    widget: select
  - property: assignee
    widget: search
  - relation: verantwoordelijk_voor
    direction: incoming
    label: Verantwoordelijke
```

| Field       | Type   | Description                                                     |
| ----------- | ------ | -------------------------------------------------------------- |
| `property`  | string | Property to filter on                                          |
| `relation`  | string | Relation to filter on (mutually exclusive with `property`)     |
| `direction` | string | For `relation`: `"outgoing"` or `"incoming"`; inferred when omitted |
| `widget`    | string | For `property`: `"select"`, `"multi-select"`, or `"search"`    |
| `label`     | string | Optional display label override                                |

**Relation filter controls** render as a **target selector** populated with the
display titles of the relation's target entities — a plain `<select>` for a
small set, upgrading to a typeahead combobox above ~10 options. `direction:
incoming` pulls candidates from the relation's source types (`from`); `outgoing`
(default) from its target types (`to`). Each option is labelled `Title (ID)`.
The value the filter matches on is the target's **ID**, so a saved or
deep-linked filter keeps working when the target is renamed.

**Property filter controls** without declared `values:` render as a text box.
On a `string` property it matches case-insensitively on a substring (`filter[x][contains]`);
on other types (dates, numbers) it matches the exact value.

Notes:

- Two targets with the same display title are separate options, told apart by
  their IDs.
- A value that is a display title still matches, for links made before the
  filter used IDs. This fallback is deprecated. A value that is the ID of a
  target you can read matches that target only, never another target's title.
- The candidate list is fetched from the target types' entities; a type with
  more than ~100 entities has its option set truncated.
- A relation whose name is not a plain identifier (e.g. contains a hyphen)
  cannot be deep-linked as a filter (the URL parser only accepts
  `[a-zA-Z_][a-zA-Z0-9_]*` filter keys).
- Kanban boards use the same filter controls as lists: the same widgets, the
  same URL sync, and the same server-side filtering, relation controls
  included. When two screens of one entity type configure the same relation
  control with different `direction:`s, lists win over kanbans, then the lowest
  ID; a load-time warning names the ignored one.

### URL Sync for Filters

Interactive filter selections are mirrored into the page's URL query string so
lists and kanban boards are deep-linkable and survive browser back/forward. The
format is bracketed:

```text
/list/all_tasks?filter[status]=open
/list/all_tasks?filter[due_date][lte]=$today
/list/all_tasks?filter[tags][in][]=urgent&filter[tags][in][]=blocker
```

Rules:

- The implicit equality form (`filter[prop]=value`) is the most concise; it
  matches the API's default `eq` operator.
- Operator suffixes (`[lte]`, `[gt]`, `[contains]`, `[in]`, …) follow the same
  names as the REST API operators. The full list is `eq`, `ne`, `contains`,
  `in`, `lt`, `lte`, `gt`, `gte` — see the ["Static Filters"](#static-filters)
  section above for semantics.
- Unknown operators (typos like `[equals]`) and malformed filter keys
  **reject the request with HTTP 400** (`invalid_filter`, naming the bad
  operator). The earlier skip-with-a-warning behavior still returned the
  unfiltered superset — silently bypassing the filter it claimed to
  fail-closed on — and let a config typo hide for months.
- An ordered filter (`lt`, `lte`, `gt`, `gte`) on a `date` in the default
  format reads only a stored day, `YYYY-MM-DD`. A row whose date holds a
  timestamp, such as `2026-01-15T10:00:00Z`, never matches it; the
  `canonicalize_dates` migration step rewrites such values. The step leaves a
  value it cannot read as a date, such as `2026-01-15T10:00` without seconds,
  as it is and reports it in a note. A bound that is a
  day, such as `2026-01-15` or `$today`, lets the store apply the filter in
  its query and page the list itself, unless something else in the request
  needs the slower path (a search text, a page scope, or a condition the
  store cannot answer). `$today`, `$tomorrow` and `$yesterday` are UTC days.
- Multi-value filters use the repeated array form (`filter[prop][in][]=a&…`).
  Only `in` and `ne` join all repeated values; other operators take
  last-write-wins if a key appears multiple times.
- Static `filters:` entries (the always-active list config above) take
  precedence: a URL filter on the same property is dropped with a console
  warning rather than silently overriding the locked scope. **Important:**
  the lock is whole-property granularity, not per-operator — a static
  `filter[date][gte]=2024-01-01` blocks *any* URL filter on `date`,
  including `filter[date][lte]`. If you need a range combined with a static
  lower bound, define both bounds in `app.yaml` rather than via URL.
- Text-input filters debounce at 250ms — typing into a search filter only
  fires one backend request after you stop typing, not one per keystroke.
- Clearing all filters from the FilterBar removes every `filter[*]` param
  from the URL while preserving non-filter params (`from`, `sort`, `page`,
  `scope`).

### Sort Configuration

Sort supports multiple criteria as a list. The first entry is the primary sort key:

```yaml
sort:
  - property: priority
    direction: desc
  - property: due_date
    direction: asc   # "asc" (default) or "desc"
```

You can also sort a list by the virtual property `id` (entity ID).

In the browser, the Sort menu in the page header picks the sort. Shift-click on
column headers adds a second or third key. The menu lists every key, marks the
direction of each, and shows "Sort: Title +1" on its button when more than one
key is set. Click a listed key to flip its direction, and again to remove it.
A board keeps its sort in the URL (`?sort=-title`), as a list does, so the link
shares it and a reload keeps it.

**Enum properties sort in their declared order.** A `status` whose schema lists
`values: [backlog, ready, in-progress, done]` sorts in that order rather than
alphabetically, so writing the enum in workflow order gives the right sort for
free. A value the schema no longer declares sorts after every declared one.
This applies to any property whose type declares `values:`, including a custom
type shared by several properties.

Everything else compares as text, byte by byte — so sorting is case-sensitive
(`Zebra` before `apple`) and not numeric (`item10` before `item9`). A date
declaring a non-default `format:` therefore sorts lexically, not
chronologically; store dates in the default ISO form if you need chronological
order.

That rule is what every storage backend can express, which is why it is the
rule: a sort the database cannot perform would force the whole entity type to
be loaded and sorted in memory for every page.

An entity that lacks the sort property sorts as if it held the largest value:
after every entity that has one when ascending, before them when descending.
Ties break by entity ID ascending, in both directions, so paging is stable.

On the PostgreSQL backend a sorted list page is served straight from an index
when the sort keys are string-shaped properties, including enum keys (see the
PostgreSQL guide on derived list indexes).

If no sort is configured, the list falls back to the entity type's `default_sort` from the schema,
or sorts by ID ascending.

The search bar also supports `sort:` clauses (see [Query Syntax](#query-syntax) below).

> **Migration**: If your config uses the old single-object format (`sort: {property: ..., direction: ...}`),
> run `rela migrate` to convert it to the list format.

### Grouping (`group_by`)

`group_by` splits a list into sections by one property. The short form names
the property:

```yaml
lists:
  tasks:
    entity: task
    group_by: status
```

The long form can rename and colour the sections and change how many rows the
list loads:

```yaml
lists:
  tasks:
    entity: task
    group_by:
      property: status
      groups:
        - value: in-progress
          label: "In progress"
          color: green
        - value: blocked
          color: red
      max_rows: 1000
```

| Key        | Type   | Description |
|------------|--------|-------------|
| `property` | string | The property to group by. Required. It must be a single value, not a `list: true` property. |
| `groups`   | list   | Optional. Per value: `value` (required, must be one of the enum's values), `label`, and `color` (any [color name](#color-names): a hue such as `red`, a shade such as `red/700`, or a name under `palette.colors`). Needs an enum property. |
| `buckets`  | string or map | `relative` groups a date by how far away it is; a map such as `{ by: month }` groups it by calendar unit. See [Date buckets](#date-buckets). |
| `labels`   | map    | Section titles for the date buckets. Only with `buckets`. |
| `max_rows` | int    | How many rows the list loads, from 1 to 2000. Default 500. |

A grouped list that has a `create_form` shows **Add** in each section, so the
header **New** button is hidden.

The sections depend on the property:

- **An enum** gets one section per declared value, in the schema's order. A
  value with no rows still gets a section, so you can add a row to it,
  unless the list's filters rule the value out: under `status != done` there
  is no "done" section. `groups:` only renames and colours sections; it does not choose or reorder
  them. A section title falls back to the enum's own label, then to the value.
- **Any other property** gets one section per distinct value, in sort order.
- Rows without a value go in a last section, **(none)**, shown only when there
  are such rows.

The column for the grouped property is hidden, since each section heading
already names its value. A list grouped by date buckets keeps its date column,
because a bucket spans several days.

A grouped list is not paged. It loads all its rows, up to `max_rows`, sorted
by the group property first and then by the list's own sort. If the list holds
more rows than that, a notice above the table says how many it shows. Narrow
the list with a filter or a `condition:` to see the rest; the section counts
then count only the loaded rows.

Each section has an **Add** button. A row created from it starts with the
section's value, so it lands in that section. **Create & add another** is not
offered from a section, because the form clears itself for the next record and
would lose the value.

You can close a section with its arrow. The browser remembers which sections
you closed, per list.

### Computed groups

A list can also be grouped by conditions instead of by one value. Leave out
`property` and `relation`, and give each group an `id` and a `condition:`.
The condition uses the same language as a list's `condition:`. A row goes in
the first group whose condition it matches. One group without a condition may
come last: it takes every row the others did not. Rows that match no group go
in a trailing **Other** section.

```yaml
lists:
  todos:
    entity: todo
    group_by:
      groups:
        - id: today
          label: Today
          condition: "entity.start_date ~= nil and entity.start_date <= today()"
        - id: evening
          label: This evening
          condition: "entity.part_of_day == 'evening'"
        - id: anytime
          label: Anytime
```

The server evaluates the conditions on each served page, after the access
rules have removed the fields the reader may not see. A condition over a hidden
field sees no value, so the group a row lands in says nothing about that
field. `today()` is the date in UTC, as in every other condition.

Each `id` must match `^[a-z0-9_-]+$` and be unique, and a list may have at most
20 groups. Empty groups are not shown. A computed grouping cannot use `buckets`
or a group `value`.

### Date buckets

With `buckets: relative`, a `date` or `datetime` property groups rows by how
far away the date is:

```yaml
lists:
  my_tasks:
    entity: task
    group_by:
      property: due
      buckets: relative
      labels:
        overdue: "Te laat"
        today: "Vandaag"
```

The buckets, in order, and their default titles:

| Bucket        | Default title | Holds |
|---------------|---------------|-------|
| `overdue`     | Overdue       | Before today |
| `today`       | Today         | Today |
| `tomorrow`    | Tomorrow      | Tomorrow |
| `next_7_days` | Next 7 days   | 2 to 7 days from today |
| `later`       | Later         | More than 7 days from today |
| `no_date`     | No date       | No value, or a value that is not a date |

`labels` may rename any of these; another key is a config error. So is setting
both `groups` and `buckets`. Only buckets with rows are shown.

Buckets count calendar days, not hours: a task due at 09:00 tomorrow is in
**Tomorrow** at 23:00 today. A `date` value is a calendar day and is the same
day everywhere. A `datetime` falls on a day in the reader's display time zone
(see [Datetime fields and time zones](#datetime-fields-and-time-zones)). The
buckets move on at midnight without a reload.

The **Add** button of **Today** and **Tomorrow** fills in that date on a `date`
property. The other buckets span more than one day, and a `datetime` needs a
time as well, so they fill in nothing.

`buckets: relative_weeks` replaces `next_7_days` with two buckets, in this
order: `this_week` (after tomorrow, up to and including Sunday) and `next_week`
(the following Monday to Sunday). A week starts on Monday. `later` then holds
everything after next week. A bucket with no rows is not shown, so on a Sunday
there is no **This week**. `labels` takes these keys instead of `next_7_days`.

### Calendar buckets

A mapping under `buckets:` gives one section per calendar day, week, month or
year:

```yaml
lists:
  upcoming:
    entity: todo
    group_by:
      property: start
      buckets: { by: day, for: 7d, then: month }
  logbook:
    entity: todo
    filters:
      - { property: completed, operator: "!=", value: "" }
    group_by:
      property: completed
      buckets: { by: month, order: desc }
```

| Key     | Description |
|---------|-------------|
| `by`    | `day`, `week`, `month` or `year`. Required. |
| `for`   | A number of days, such as `7d`, from 1 to 366. Only with `by: day`. Each day from today to the last day of the window gets a section. An earlier date goes in **Overdue**. A later date goes in the `then` sections, or in one **Later** section. |
| `then`  | `week`, `month` or `year`: the sections after the `for` window. Needs `for`. |
| `order` | `asc` (the default) or `desc`, for newest first. `desc` cannot take `for`. |

Without `for`, every date gets a section of its unit, past dates included.

- A week starts on Monday. Its section is titled with its Monday, such as
  "Week of 23 Nov".
- A day section is titled **Today**, **Tomorrow**, or with the date, such as
  "Thu 26 Nov". A month is titled "November 2026", a year "2026". A date in
  another year shows its year.
- The first `then` section can be partial: after a 7-day window it holds only
  the rest of its month.
- `labels:` can rename only the fixed sections: `no_date`, `today` and
  `tomorrow` with `by: day` (no `tomorrow` with `for: 1d`), `overdue` with
  `for`, and `later` with `for` and no `then`. Another key is a config error.
- `{ by: day }` without `for` still names today's and tomorrow's sections
  **Today** and **Tomorrow**, also with `order: desc`.
- **Add** in a day section fills in that date on a `date` property.
- Sections follow the same time zone rule as relative buckets.

The list loads at most `max_rows` rows, in the order of the sections. Two
cases can fill that with rows you did not want:

- With `order: desc`, rows without a date are loaded first. Filter them out,
  as the logbook above does, when the list is long.
- With `for`, all overdue rows are loaded before today's. Filter old dates out
  with a `condition:` when there can be many.

> **Note**: The buckets are worked out in the browser, in the reader's time
> zone. A `condition:` that uses `days_between(entity.due, today())` is worked
> out on the server, in the server's time zone. Near midnight, a reader in
> another time zone can therefore see a row under **Today** that the condition
> counts as tomorrow, or the other way round.

### Manual order

`order: manual` lets each user drag the rows of a list into their own order.

```yaml
lists:
  todo:
    entity_type: todo
    title: Today
    order: manual
```

The order belongs to the user, not to the entities. It is stored outside the
graph, so moving a row writes no entity and no audit record. Each user sees
the rows they placed first, in their order, and the rest in the list sort.

The order applies until the user sorts the list by a column. On a grouped
list a row moves only within its section. A list grouped by a relation or by
date buckets cannot use `order: manual`. On an entity page tab whose rows are
in the order of an orderable relation, the relation order wins.

### Lists with several types

A list can show rows of more than one entity type. Name the types under
`entity_types` instead of `entity_type`:

```yaml
lists:
  inbox:
    title: "Inbox"
    entity_types: [ticket, bug]
    columns:
      - property: title
        link: detail
      - property: status
    sort:
      - property: title
        direction: asc
    create_forms:
      ticket: create_ticket
      bug: create_bug
```

- An abstract type in `entity_types` stands for all its variants. A type
  that appears twice, directly or through an abstract type, is an error.
- A list whose `entity_types` names one type behaves as if it had
  `entity_type`.
- Every property that a column, `sort`, `filters` or `filter_controls`
  names must exist on every type, with the same type, `list:` and
  `values:`. Rows properties and roll-ups are not allowed.
- `condition:` applies to every type and is checked against each.
- Relation, busy and toggle columns and relation filter controls are not
  allowed.
- These keys are not allowed on such a list: `create_form` (use
  `create_forms`), `create_world`, `edit_form`, `detail_view`, `actions`,
  `toolbar_actions`, `export_render`, `group_by`, `order`, `suggestions`
  and `assign`.
- Such a list cannot be the source of a navigation `items_from`, a page
  tab, a grid, a dashboard card, a command's `available_on` or an
  `assign` action.

The rows come from `GET /api/v1/_lists/{id}/rows`. It takes `page`,
`per_page`, `sort`, `q`, `fields`, `query_scope`, `world` and
`filter[...]`. Each row carries its own `type`. The rows are merged in the
list's sort order, with ties broken by id, and the total is the sum over
the types. Each type is read under the caller's own access rights, so a
type the caller may not read adds no rows. A page beyond the first 10,000
rows is refused with `invalid_page`. The response's `_actions` holds a
`create:<type>` entry for each type the caller may create.

`GET /api/v1/{type}?list_id=<id>` refuses a list with several types.

## Queries

A query is a named selection of entities that an app reads by name. rela
applies the whole selection on the read, so every app that names the query gets
the same rows. How the rows look (columns, boards, colours) belongs to the app.

```yaml
queries:
  open_tickets:
    entity_type: ticket
    where: "entity.status ~= 'done'"
    filters:
      - property: kind
        operator: "!="
        value: spike
    sort:
      - property: priority
        direction: desc
    marks:
      late: "entity.due ~= nil and entity.due < today()"
    params:
      status: { property: status }
      late: { mark: late }
      owner: { relation: assigned-to, direction: outgoing }
    facets: [status, priority]
    anchors:
      - relation: affects
        direction: outgoing
```

| Field          | Description                                                                                  |
| -------------- | -------------------------------------------------------------------------------------------- |
| `entity_type`  | The type the query reads. Give this or `entity_types`                                        |
| `entity_types` | The types of a [query over several types](#several-types-in-one-query)                       |
| `where`        | Condition over the entity, in the language of a list's [`condition:`](#conditions-condition) |
| `filters`      | [Static filters](#static-filters), as on a list                                              |
| `query_scope`  | One of the type's [query scopes](#query-scopes). Always applied                              |
| `sort`         | Default order                                                                                |
| `marks`        | Named conditions. A param can switch one on                                                  |
| `params`       | Parameters a request may set. Each names one `property`, `mark`, `query_scope` or `relation` |
| `facets`       | Properties a request may group by                                                            |
| `anchors`      | Relations a request may narrow by. `direction` is seen from the row                          |

Names of queries, marks and params start with a lowercase letter and hold only
lowercase letters, digits and underscores, up to 64 characters. rela checks the
section when it loads the project and refuses an unknown property, relation,
scope or operator. A `where` or mark that does not compile is refused by
`rela validate` only: the server starts, logs the problem, and answers a read
that uses the condition with HTTP 500. A filter needs a value, and a property
takes one filter per operator; use `where` for anything else. An anchor or a
relation param needs `direction` when a type is on both sides of the relation,
or when the query's types are on different sides.

### Reading a query

Name the query in `query_id` on the list read of its type:

```http
GET /api/v1/tickets?query_id=open_tickets&p.status=open&p.status=review
GET /api/v1/tickets?query_id=open_tickets&p.late=true&group_by=status
GET /api/v1/tickets?query_id=open_tickets&via=0&context=CMP-1
GET /api/v1/tickets?query_id=open_tickets&p.owner=USR-1,USR-2
```

| Parameter           | Description                                                                         |
| ------------------- | ----------------------------------------------------------------------------------- |
| `p.<param>`         | Value of a declared param. Repeat it to match any of several values                 |
| `via` and `context` | Rows related to entity `context` through the anchor with index `via`, counting from 0 |
| `group_by`          | One or more declared facets                                                         |
| `sort`              | A declared facet, a property of the query's `sort:`, or `title`                     |
| `q`                 | Search text, as on a list read                                                      |

`group_by` takes a single-valued text, enum or date property. Other facets can
only be sorted by.

For a single type, `presentation_list` names a list of that type whose
computed groups and personal manual order apply to the query results.
The query still supplies all filters and conditions. For example,
`?query_id=open_tickets&presentation_list=todo&manual_order=1` shows
the reader's own order for `todo` among the matching tickets. Send the
same parameters to `POST /api/v1/_list_order` to move a matching row.
A shared order belongs to the parent through an ordered relation.

Rows read through `via` follow the relation's manual order when the relation is
orderable on the side of `context` and neither the request nor the query sorts.

A `mark` or `query_scope` param takes `true` or `false`.

A `relation` param takes ids of related items, separated by commas, or the
param repeated. It keeps the rows that are linked to one of them over the
relation. `direction` is seen from the row, as on an anchor: `incoming` means
the relation points to the row. An id may name a face, as `context` can. The
param works like a second anchor. It narrows the rows of `via`, of a page tab
and of the other params, and it never compares titles. An id the reader cannot
see, an id that does not exist and an id of another type add no rows, the same
as an item without links. A param without ids does not narrow the rows. A
request names at most 20 ids in all relation params, each of at most 256
bytes; more is a `400`. `GET /api/v1/_queries/{id}/rows` takes the param as
well. Paging and the other
list parameters that do not select rows work as on a list read.

A parameter the query does not declare is refused with `400`. An unknown query,
or a query of another type, is a `404`. A `context` the reader cannot see gives
the same `404` as one that does not exist.

When the query's own `sort` names a property that `visible:` hides from the
reader, the rows come in order of their id, and `meta.sort_ignored` names the
property. A sort that the request asks for is refused with `400` instead, and so
is a query with a filter on a hidden property. At startup rela warns about each
property a query uses that some role cannot see.

### Several types in one query

List the types in `entity_types` in place of `entity_type`. The rows of all types
come back as one list, with one order and one total:

```yaml
queries:
  my_open_work:
    entity_types: [ticket, bug]
    where: "entity.status ~= 'done'"
    sort:
      - property: due
    anchors:
      - relation: assigned-to
        direction: outgoing
```

An abstract type stands for all its variants. A query has at most 20 types. Each
type must fit the whole query:

- Every property that the query filters, sorts or groups on has the same
  definition on every type. A roll-up is refused.
- `where` and each mark are valid for every type, and every type has the
  `query_scope`.
- Every type is on the same side of an anchor's relation.

rela checks this when it loads the project. A new variant of an abstract type
can therefore make an existing query invalid.

Read the rows by the name of the query:

```http
GET /api/v1/_queries/my_open_work/rows?sort=-due&page=2
GET /api/v1/_queries/my_open_work/rows?via=0&context=USR-1
```

This address also serves a query with one type. `GET /api/v1/{type}?query_id=`
answers `404` for a query with several types.

The address takes the params of the query, `page`, `per_page`, `sort`, `q`, `via`
and `context`, `include`, `field_verdicts`, `comment_counts`, `world` and `as_of`.
It refuses every other parameter with `400`, also `group_by`. `include` goes at
most three relations deep. `q` has at most 1,000 characters and does not combine
with `as_of`. See [Limits of a list read](#limits-of-a-list-read) for the limits
that hold on every address with rows.

For a query with several types:

- `sort=title` needs the same definition of `title` on every type.
- Without a sort the rows come in order of their id, also with `via`. The manual
  order of a relation is not used.
- `page` × `per_page` × the number of types is at most 10,000. A deeper page is a
  `400`, and `has_more` is `false` on the last page within the limit.
- The database selects the rows of most queries. Otherwise rela reads the rows of
  each type and selects them itself. It then reads at most 20,000 rows that the
  reader can see, and answers `422` (`read_too_large`) when there are more. This
  can differ per role, because a hidden property can keep the database from
  selecting the rows. Narrow the query with `filters`, a param or `via`.

**A query is not access control.** Every read still goes through the ACL, and
anyone who may read the type can also read it without `query_id`. Use `acl.yaml`
to restrict what a role can see.

### Limits of a list read

These rules hold for `GET /api/v1/{type}`, `/api/v1/_lists/{id}/rows` and
`/api/v1/_queries/{id}/rows`. A request that breaks one gets a `400`, unless the
table says otherwise.

| Part | Rule |
| ---- | ---- |
| Query string | rela must be able to parse it, and every value must be valid UTF-8 text without a NUL character |
| `sort` | At most 100 different properties. When it names a property again, only the first counts |
| `page` | `page` × `per_page` must fit a 64-bit number (`invalid_page`). A smaller page past the end is empty |
| `q` | See [Limits of a search](#limits-of-a-search) |

The `Link` header gives the first, previous, next and last page of the same
request. rela leaves the header out when it is longer than 2 KB, because a proxy
can refuse a long header. `meta` in the answer always holds `total`, `page`,
`per_page` and `has_more`. Use those to ask the next page: repeat the request with
another `page`.

### Limits of a search

A search text (`q` on a list read or on `/api/v1/_search`, a `query:` in the
configuration, `rela.search` in a script, or `search_entities` in MCP) has at most
50 different words of at most 1,000 characters. A word that is repeated counts
once. The filters in a search, such as `type:ticket`, do not count.

With the search index of a project in files, `*` in a word stands for any letters
and `?` for one letter. These limits hold for words with `*` or `?`:

- A search has at most five of them, of at most 100 characters each.
- A word with `*` has at most five wildcards.
- A word that starts with a wildcard needs three letters in a row: `*port` works,
  `*rt` does not.

A word of only `*` finds everything. A word of only `?`, `??` or `???` finds every
row with a word of that length. These four need no letters.

A search over a limit does not run. The API answers `400` (`invalid_search`), and a
script or MCP gets an error that names the limit. The limits look at the search
text only, never at the stored rows, so an error tells nothing about rows the
reader cannot see.

### Hidden properties in a search

A search on `/api/v1/_search`, and a `_position` scope with `"source": "search"`,
may filter (`status:open`, `prop:due<2026-01-01`) and sort (`sort:priority`) only
on properties the reader sees on every row. This is the rule a list read applies
to `filter[...]` and `sort`. A term or sort key on another property is refused
with `400` (`property_not_visible`), and the answer names the property.

- A search with `type:` is checked on the types it names. A search without one is
  checked on every type. The `type` parameter of `/api/v1/_search` counts as a
  `type:` in the search.
- The `type` parameter of `_position` does not narrow the check, because the search
  runs on every type before rela picks the rows of that type.
- A search with `as_of` is checked by the rules of the past version, which may hide
  more. A list read with `as_of` checks `filter[...]` and `sort` the same way.
- A search names at most 100 different properties in its terms and sort keys
  (`invalid_filter`).
- Free text needs no check: it matches only the fields the reader sees.

A dashboard card with `query:` runs through `/api/v1/_search` too, so a reader who
does not see a property the card filters or sorts on gets the `400` there. rela
warns about such a card when it loads the configuration.

## Views

Views define read-only detail pages that traverse the entity graph to display related data,
adapted for rendering as HTML sections.

### Basic View

```yaml
views:
  ticket_report:
    title: "Ticket Report"
    entry:
      type: ticket

    traverse:
      - from: entry
        follow: blocks
        collect_as: blocked_tickets
      - from: entry
        follow_incoming: blocks
        collect_as: blocked_by
      - from: entry
        follow: tagged
        collect_as: labels

    sections:
      - heading: "Ticket"
        source: entry
        display: properties
        fields:
          - property: status
          - property: priority
          - property: assignee

      - source: entry
        display: content

      - heading: "Blocks"
        source: blocked_tickets
        display: table
        columns:
          - property: title
            label: "Title"
            link: detail
          - property: status
            label: "Status"
        empty_message: "No blocked tickets"
```

#### Selecting a view over the API

`GET /api/v1/_views/{type}/{id}` runs the type's view, or a default built from
the schema when the type has none. A client can name the view with `?view=`:

```http
GET /api/v1/_views/ticket/TKT-1?view=ticket_report
```

The entry is checked against the ACL the same way with or without `view`. The
request is refused in these cases:

- A name that is not under `views:` is a `404` with code `view_not_found`.
- A view whose `entry.type` is another type is a `400` with code
  `view_type_mismatch`.
- An empty or repeated `view` parameter is a `400` with code `invalid_view`.

The error names the view, because view names are configuration in your
repository, not secrets. These checks run before the entry is read, so they
give the same answer for a hidden, a missing and a visible entity.
A live subscription to a view path keeps its `view` parameter.

The schema allows one view per entity type, so `view` names the view the
request would get anyway. A client uses it to fail clearly when the
configuration no longer has the view it expects.

### View Fields

| Field      | Type   | Description                                    |
| ---------- | ------ | ---------------------------------------------- |
| `title`    | string | Page heading                                   |
| `entry`    | object | Entry entity type                              |
| `traverse` | list   | Graph traversal rules                          |
| `sections` | list   | Display sections                               |

### Entry

```yaml
entry:
  type: ticket   # Entity type of the entry entity
```

When a user opens a view, the entry entity is determined by the URL. For example,
clicking a ticket row in a list opens the page of that ticket, which shows the
view whose `entry.type` is `ticket`. A type has at most one view.

### Traverse Rules

Traverse rules collect related entities into named collections:

```yaml
traverse:
  # Follow outgoing relations
  - from: entry
    follow: blocks
    collect_as: blocked_tickets

  # Follow incoming relations
  - from: entry
    follow_incoming: tagged
    collect_as: labels

  # Chain from a previous collection
  - from: blocked_tickets
    follow: tagged
    collect_as: blocked_labels

  # Recursive traversal
  - from: entry
    follow: dependsOn
    recursive: true
    max_depth: 5
    collect_as: dependencies

  # Filter results with where clause
  - from: entry
    follow_incoming: partOf
    collect_as: functions
    where: "type = function"

  # Filter by property value
  - from: entry
    follow_incoming: partOf
    collect_as: active_items
    where: "status = active"
```

| Field             | Type   | Description                                        |
| ----------------- | ------ | -------------------------------------------------- |
| `from`            | string | Source: `"entry"` or a collection name              |
| `follow`          | string | Outgoing relation type to follow                   |
| `follow_incoming` | string | Incoming relation type to follow (reverse)         |
| `collect_as`      | string | Name for the collected entities                    |
| `recursive`       | bool   | Follow the relation transitively                   |
| `max_depth`       | int    | Maximum recursion depth                            |
| `where`           | string | Filter expression to select matching entities      |
| `condition`       | string | Predicate expression, ANDed with `where` (see below) |
| `mentioned_by`    | bool   | Collect the entities whose body mentions the entry (see below) |

#### Backlinks: `mentioned_by`

A `mentioned_by` step collects the entities whose markdown body mentions the
entry as a code span holding its id, such as `` `FEAT-001` ``. These are the
same backlinks the built-in "Mentioned by" panel lists. The step lets you place
them in a section of your own and choose how they look.

```yaml
traverse:
  - from: entry
    mentioned_by: true
    collect_as: mentions
    where: "status != done"   # optional
```

- The step takes `from: entry` only. It cannot be combined with `follow`,
  `follow_incoming`, `recursive` or `max_depth`, and it needs a `collect_as`
  no other step uses.
- It collects at most 200 sources, in id order. `where:` filters while the
  step collects, so the 200 are matching sources. A `condition:` does the
  same.
- When more matching sources exist, or the backlink index scan reaches its
  limit, the section shows a note that only part of the list is shown. A
  section `sort:` orders the collected sources; it does not pick which 200
  are collected.
- Sources you may not read are never collected, and each source appears at
  the face the world serves.
- Any type can mention the entry, so the collection can hold several types.
  Use `fields_by_type` or `columns_by_type` on the section to give each type
  its own fields or columns (see [Per-type fields and columns](#per-type-fields-and-columns)).
- A view that collects backlinks hides the built-in "Mentioned by" panel on
  that type's page, so the backlinks are not shown twice. A `mentioned_by`
  collection that no section shows is a load error.
- Side panels do not support `mentioned_by`.
- A command with `kind: view` receives the same collection, so a script sees
  at most 200 backlinks.

#### Where Clause Syntax

The `where` clause filters traversed entities using simple expressions:

```text
property = value    # Equality
property != value   # Inequality
```

The special pseudo-property `type` matches the entity type:

```yaml
where: "type = function"     # Only function entities
where: "type != component"   # Everything except components
```

Regular properties use schema-aware matching:

```yaml
where: "status = active"     # Match status property
where: "priority != low"     # Exclude low priority
```

#### `where:` under a world

When a view is requested with `?world=<name>`, a `where:` clause is evaluated
against the face that world resolved, not against some other face. Under
a world that selects `published`, `where: "status = active"` reads the
published face's `status`. A page that rendered published content while
filtering on draft values would contradict itself, so the filter follows the
page. Filters on the `type` pseudo-property are unaffected, because an entity's
type is the same on every face.

A `where:` that does not parse is a load error, so `rela validate` and the
server refuse it. A `where:` on a property the entity's type does not declare
matches nothing for that entity.

#### Traverse conditions (`condition:`)

A `where:` holds one clause. When a step needs `and`, `or`, `not` or grouping,
use `condition:`. It is a predicate expression in the same language as a
list's [`condition:`](#conditions-condition), evaluated for every entity the
step collects and ANDed with `where:`.

`entity.type` is the entity's type and `entity.id` its id, so one step can
select by type and by property at once:

```yaml
traverse:
  # Only the finished tasks.
  - from: entry
    follow: bestaat_uit
    collect_as: afgerond
    condition: "entity.type == 'taak' and entity.status == 'gereed'"

  # The unfinished tasks, and every sub-project.
  - from: entry
    follow: bestaat_uit
    collect_as: lopend
    condition: >-
      entity.type == 'project'
      or (entity.type == 'taak' and entity.status ~= 'gereed')
```

- The condition is compiled at load for every type the step can collect: the
  `to:` types of a `follow:` relation, the `from:` types of a
  `follow_incoming:` relation, and every type for `mentioned_by`. A `where:`
  on `type` runs first and narrows that set. If the condition does not
  compile for one of the types, `rela validate` refuses the config and names
  the view, the step and the type. The server logs the same message and
  starts. Without any compiled programs the view fails immediately. With
  a partial set, it fails only if the step collects an entity of a type
  missing its program after filtering by `where:` and read access.
- A property that another collected type declares, but this entity's type
  does not, reads as `nil`. So `entity.status == 'gereed'` is false for a type
  without a status, and `entity.status ~= 'gereed'` is true. Note the
  difference with `where:`, which leaves out an entity whose type lacks the
  property.
- On such a property only `==` and `~=` compile. A comparison such as
  `entity.vervaldatum < today()` could only fail for a type without the
  property, so it is a load error. Narrow the types first with
  `where: "type = taak"`.
- A property no collected type declares is a load error.
- The language is Lua, as in a list `condition:`: not-equal is `~=`, strings
  take quotes, and `and`/`or`/`not` are words. The `where:` spelling
  `status = gereed` is refused.
- The condition reads only the fields the reader may see. A hidden field
  reads as `nil`. Like `where:`, it reads the face the world resolved.
- `related(...)` is not available in a traverse condition. The step runs up to
  ten times while the view collects, and each run would cost a store query.
- Side panels do not support `condition:`; use `where:` there.

### Sections

Sections define how collected entities are rendered on the page:

```yaml
sections:
  - heading: "Properties"
    source: entry
    display: properties
    fields:
      - property: status
      - property: priority
        label: "Priority Level"

  - heading: "Description"
    source: entry
    display: content

  - heading: "Related Items"
    source: related_items
    display: table
    columns:
      - property: title
        label: "Title"
        link: detail
      - property: status
        label: "Status"
    empty_message: "No related items found"
```

| Field           | Type   | Description                                             |
| --------------- | ------ | ------------------------------------------------------- |
| `heading`       | string | Section heading (optional; omit for no heading)         |
| `source`        | string | `"entry"` or a traverse collection name                 |
| `display`       | string | Display mode (see below)                                |
| `render`        | string | `display` (default) or `input` — see Field Render Modes |
| `fields`        | list   | Properties to show (`properties`, `content`, `cards`, `list` modes) |
| `columns`       | list   | Column definitions (`table` mode; `nested` uses the two keys below) |
| `children`      | string | Collection to nest under each row (`nested` mode; required) |
| `parent_columns`| map    | `nested` mode: columns for the source level, keyed by entity type |
| `child_columns` | map    | `nested` mode: columns for the child level, keyed by entity type |
| `fields_by_type`| map    | Per-type `fields`, keyed by entity type (`list`, `cards`, `content`, `properties`) |
| `columns_by_type`| map   | Per-type `columns`, keyed by entity type (`table`) |
| `sort`          | list   | Sort keys for a flat section (`list`, `table`, `cards`) |
| `parent_sort`   | list   | `nested` mode: sort keys for the source level            |
| `child_sort`    | list   | `nested` mode: sort keys for the child level             |
| `group_by`      | string | Property to group entities by                           |
| `empty_message` | string | Text shown when the collection is empty                 |
| `hide_empty`    | bool   | Leave the section out when the collection is empty (see below) |
| `hide_empty_fields` | bool | Leave out fields without a value (`properties` on `source: entry`; see below) |
| `hide_type`     | bool   | Leave the entity type label off the rows (`list`, `cards`, `content`; see below) |
| `hide_id`       | bool   | Leave the entity ID off the rows (`list`, `cards`, `content`, `nested`; see below) |
| `permission`    | string | Show the section only to holders of this permission (see below) |
| `link`          | string | `detail` links entity titles to their detail pages      |
| `create`        | map    | Offer a "create related entity" button (see below)      |
| `totals`        | list   | Entry properties shown under the table (`table` mode; see Editable table cells) |

Each entry under `fields:` takes:

| Field      | Type   | Description                                                  |
| ---------- | ------ | ------------------------------------------------------------ |
| `property` | string | Property name                                                |
| `relation` | string | Relation to show as a field, instead of `property` (see below) |
| `direction` | string | Relation fields only: `outgoing` (default) or `incoming` (see below) |
| `style_from` | string | Relation fields only: enum property of the shown entities that colours each one (see below) |
| `label`    | string | Display label (defaults to the schema label, then the raw property name) |
| `span`     | int    | Width on the 12-column grid (1-12; omit for full width)      |
| `render`   | string | `display` or `input`; overrides the section's `render`        |
| `widget`   | string | Which widget renders this property (see Widget Overrides)    |

#### Relation fields

A `relation:` field shows the entry's outgoing edges of that relation as a
field among the properties, instead of a section of its own. It shows the
target titles. With `render: input`, a menu lists the candidates:

- On a relation with `max_outgoing: 1`, picking a target replaces the current
  one in one write.
- On any other relation, each pick adds or removes that target.

```yaml
sections:
  - heading: Details
    source: entry
    display: properties
    render: input
    fields:
      - relation: has_status
        label: Status
        span: 6
      - property: deadline
        span: 6
```

With `style_from: <property>`, each target shows as a badge with the target's
title, coloured by that property's value under `styles:`. The property must be
an enum on every target type. For example, statuses with a `categorie` enum:

```yaml
styles:
  statuscategorie:
    actief: blue
    gereed: green

# in the view section
fields:
  - relation: heeft_status
    label: Status
    style_from: categorie
```

With `direction: incoming`, the field shows the edges that end at the entry
instead: the titles of the entities they start at. The label defaults to the
relation's `inverse.label`, and `style_from` reads the source types. For
example, the owner of a task, when the relation runs from person to task:

```yaml
fields:
  - relation: is_responsible_for
    direction: incoming
    label: Owner
```

A pick on an incoming field writes the relation under its inverse name, so
the field can be changed only when the relation declares an `inverse`. The
server also reports whether the reader may add and remove these edges, with
[`relation_grants`](acl-security.md) included. It does not know beforehand
which entity the reader will pick. It therefore reports yes only when the
reader may write the relation from every source type, without a `when:`
condition. When one source type is refused, it reports no, although adding an
entity of another type may succeed. The write itself is always checked.

The report covers permission, not `max_incoming`. A field that already has the
maximum refuses another entity, unless the same change removes the present one.

rela refuses an incoming field on a relation with `scope: content` when a
source type has `faces:`. Such an edge belongs to one face of its source, and
the field cannot show it.

A relation field is valid only in a `source: entry` section with
`display: properties`. The relation must start at the entry type, or end at
it with `direction: incoming`. Set `property` or `relation`, not both.
`widget` does not apply. Entities the reader may not read are left out.

### Related properties in a view table

In a table section with one row type, use an outgoing relation and a property
name separated by a dot. For example, each task can display the name of its
project without copying it into the task.

```yaml
sections:
  - source: tasks
    display: table
    columns:
      - property: title
      - property: belongs-to.name
        label: Project
```

Follow several steps with `belongs-to.customer.name` to show the name of
the project's customer. Every relation in the path must be outgoing, declare
`max_outgoing: 1` and have exactly one target type. The final type must
declare the property. At each step a local property matching the remaining
dotted name takes precedence. If both a bare and a namespaced outgoing
relation match the same prefix, the configuration is ambiguous and rejected.

The cell is empty when a step is missing, any intermediate or final row is
unreadable, or the property is hidden. Each step reads a batch of visible
targets. Use this syntax for read-only `columns` on a flat view table.
Sorting, filtering, editing and nested tables are unsupported.

### Per-type fields and columns

A collection can hold several entity types: the sources of a `mentioned_by`
step, or a relation with several `to:` types. One `fields:` or `columns:` list
then fits poorly, because each type has its own properties. `fields_by_type`
and `columns_by_type` give each type its own list:

```yaml
sections:
  - heading: Mentioned by
    source: mentions
    display: table
    columns_by_type:
      ticket:
        - {property: title, link: detail}
        - {property: status}
      decision:
        - {property: title, link: detail}
        - {property: date}
    columns:                      # every other type
      - {property: title, link: detail}

  - heading: Mentioned by (cards)
    source: mentions
    display: cards
    fields_by_type:
      ticket: [{property: status}, {property: priority}]
```

- A row uses its own type's list. A type absent from the map uses `fields:` or
  `columns:`.
- A `columns_by_type` table shows one group per type, ordered by type name,
  each with its own header. It cannot be combined with `group_by`. It needs a
  `columns:` fallback unless the map covers every type the collection can hold;
  for a `mentioned_by` collection that is every type in the schema.
- Load errors: a key that is not an entity type, or a type the collection can
  never hold; a property the keyed type does not declare; an empty list; a
  fallback property that none of the remaining types declares; the key on the
  wrong display mode or on `source: entry`.
- `display: nested` keeps its own per-level keys, `parent_columns` and
  `child_columns`.

### Creating related entities from a section

By default the entity detail page is **read-only**: it shows an entity and its
neighbours, and every change happens through a form. A section can opt out of
that and offer a button that creates a new related entity, already linked to the
entity you are looking at.

```yaml
views:
  epic:
    entry:
      type: epic
    traverse:
      - from: entry
        follow: has-task
        collect_as: tasks
    sections:
      - heading: Tasks
        source: tasks
        display: table
        create:
          in: [section, header]   # default: [section]
          flow: modal             # default: modal
          types:
            task: { template: bugfix }
            bug: { template: regression }
```

| Field   | Type | Description                                                        |
| ------- | ---- | ------------------------------------------------------------------ |
| `in`    | list | Where the button appears: `section`, `header`, or both. Default `[section]` |
| `flow`  | str  | `modal` (default) keeps you on the page; `page` opens the full form |
| `types` | map  | Per-entity-type options, keyed by type (see below)                  |

Omit `create:` entirely to keep a section read-only. There is no `create: false`
— absence already means that, and a second spelling of one meaning is refused at
load.

A relation whose two ends are the same type works like any other, which is how
sub-tasks are modelled: collect the children with `follow` or `follow_incoming`
on the self-relation and add `create: {}` to the section. The new entity is
linked in the direction the section collected by.

**Which types are offered is derived, not configured.** A type appears only when
all three hold: the section's relation can reach it, a form exists that can
create it, and the user has permission to create it. So there is no list of
types to keep in step with your ACL — removing someone's `create` grant removes
their button. One reachable type renders a direct button (`+ Task`); several
render a short menu.

The button follows the grant, but it is **not** what enforces it. The server
re-authorizes the entity and the relation when the form is submitted, so a user
who edits the request by hand gets whatever their own permissions allow. That is
the same answer the create form would give them. Treat the button as a
convenience, not as the access-control boundary.

**`flow` is per section, not per type.** Which flow feels right depends on the
form, not on the entity type, and one type opening a modal while its sibling
navigates reads as a bug rather than as configuration.

- `modal` opens the create form in a dialog and refreshes the page when it
  succeeds. Good for short forms.
- `page` navigates to the full create form and returns you to the originating
  entity on submit. Good for long or multi-step forms.

**`types` is keyed by entity type** because a template variant only exists per
type — a relation reaching both `task` and `bug` has no single meaningful
template. A type you do not list still gets a button; it just opens with the
form's own default template.

| Field      | Type | Description                                            |
| ---------- | ---- | ------------------------------------------------------ |
| `template` | str  | Template variant to preselect (`templates/entities/<type>--<variant>.md`) |

A create form for a type with more than one template shows a **Template**
dropdown, and `template` sets its starting choice. The dropdown names each
variant after its file name, with `-` and `_` shown as spaces:
`task--corrective_action.md` appears as "Corrective action". The base
`<type>.md`, if there is one, appears as "Default". Switching templates after
you have entered values asks first, because the new template replaces them.

When `in:` includes `header`, the section also contributes an entry to a menu at
the top of the page. That menu is the union of the sections that opted in. It is
deduped by relation, so two sections over one relation produce a single entry.

A section can only offer this if exactly one relation filled it. A section built
from a `recursive:` traverse rule, or from a rule that starts at another
collection rather than `entry`, has no single entity to link the new one to;
declaring `create:` on one is refused at config load rather than silently
producing no button.

### Hiding the type label and ID (`hide_type:`, `hide_id:`)

A `list`, `cards` or `content` section over a collection shows each row's
type label, title and entity ID. A `nested` section shows the title and ID.
Set `hide_type: true` or `hide_id: true` to leave them off, so the title
reads on its own. Show an ID only where people need it to refer to the record.

```yaml
sections:
  - heading: Related decisions
    source: decisions
    display: cards
    hide_type: true
    hide_id: true
```

Both default to `false`, so existing views look as before. A row without a
title keeps its ID so it stays identifiable. The built-in "Mentioned by" panel
has its own switch, `entity_views.<type>.mentioned_by_hide_id`; it shows no
type label.

These keys change what the page draws. They are not access control: the type
and ID stay in the row link and in the API response. Config load refuses them
on a `properties` or `table` section, on `source: entry`, in a form side panel,
and `hide_type` on a `nested` section, which shows no type label.

### Hiding empty sections

An empty section normally stays on the page and shows its `empty_message`, or
"No items". Set `hide_empty: true` to leave the whole section out instead,
heading included, when its collection has no rows. Use it for a section that
only matters on some entities:

```yaml
sections:
  - heading: Corrective action for
    source: subjects
    display: list
    hide_empty: true
```

The section comes back the next time the page loads with a row in the
collection.

The server decides, after access control: a section whose rows you may not
read is empty for you, and hides for you. A collection that rela could only
partly fill is not known to be empty, so its section stays. That is a
`mentioned_by` collection that hit its limit, or a collection traversed from
one.

`hide_empty` is refused at config load in these cases:

- **With `empty_message`.** A hidden section shows no message, so one of the
  two keys would have no effect.
- **With `create:`.** An empty section is where the create button is most
  needed. Hiding it would remove the button exactly then.
- **With `source: entry`.** A section on the entry shows its properties or its
  body. It has no collection that can be empty.
- **Without `source:`.** The section has no collection to check.
- **In a form's `side_panel`.** The side panel does not support it. Its
  sections carry Add and Link buttons, which would disappear with the section.

### Hiding empty fields

A `properties` section shows every field it lists, and a field without a
value shows as "Empty". Set `hide_empty_fields: true` to leave those fields
out of the entity page:

```yaml
sections:
  - heading: Details
    source: entry
    display: properties
    hide_empty_fields: true
    fields:
      - property: status
      - property: due_date
      - property: customer_reference
```

A field counts as empty when it has no value, a blank text, or an empty list.
`false` and `0` are values. A file field with an attachment is not empty, and a
relation field is empty when it shows no targets. A field stays on the page
when it has comments, when it is locked by git-crypt, and in an editable
section when it is required.

Below the fields, a button shows the hidden fields, and hides them again. The
browser remembers the choice for every page. A field the page showed with a
value, or that you edited, stays while you are on the entity, so clearing it
in place does not make it disappear. The edit form always shows every field.

A field that `visible:` hides from the reader counts as empty. The page shows
such a field as "Empty" without this key, so it hides with the fields that
have no value.

Config load refuses `hide_empty_fields` on any other section and in a form's
`side_panel`.

### Sections the reader cannot use

Set `permission:` to show a section only to principals who hold that global
permission from `acl.yaml`. Other principals get the page without it, heading
included:

```yaml
sections:
  - heading: Bookkeeping
    source: entry
    display: properties
    permission: staff.manage
    fields:
      - property: eb_relation_id
      - property: org_id
```

This is a display filter, the same as `permission:` on a navigation entry or a
dashboard card. It does not protect any data. Every principal can still read
the section's configuration from `/api/v1/_config`, and can read the fields
through the entity API if `acl.yaml` lets them. To hide field values, give the
reader's role a `visible:` block in `acl.yaml`. Without an `acl.yaml`, or under
`--read-only`, every section shows.

The server also leaves out a `display: properties` section on `source: entry`
when every field in it is a property that `visible:` hides from the reader.
Such a section would show only a heading and empty labels. A section with at
least one field the reader may see stays, and so does a section with a
`relation:` field. No configuration is needed for this.

A form's `side_panel` refuses `permission:` on a section, as it refuses
`hide_empty`.

### Field Render Modes

A view section field renders as a **view-oriented display value** by default.
Set `render: input` to opt a field into inline editing:

```yaml
sections:
  - heading: "Properties"
    source: entry
    display: properties
    render: input          # section-wide default for its fields
    fields:
      - property: status   # inherits `input`
      - property: id
        render: display    # ...but this one overrides back to display
```

| Value     | Effect                                                            |
| --------- | ----------------------------------------------------------------- |
| `display` | (default) A read-oriented value. Not a disabled input — no control |
| `input`   | An editable widget that saves on change (auto-save)                |

Resolution is field-first: a field's own `render:` wins, else the section's,
else `display`. It is resolved server-side, so the value the SPA receives is
already effective.

The exception is an entity type with no `views:` entry. Its detail screen uses a
generated view whose properties section is `render: input`, so every field the
caller may write edits in place. To show such a type read-only, author a view
for it.

> **Breaking change.** Before this, inline editing was implied by write
> permission. Sections that want it must now say so with `render: input`.

`render: input` **cannot grant editability.** Effective editability is
`render: input` AND the ACL permitting the write, so `input` on a field the
caller may not edit still renders as display. Config can only narrow.

A field belonging to a state machine renders its transition control instead of
an ordinary widget when `render: input`; on `render: display` it renders the
plain value.

### Editable table cells and totals

A `display: table` section can let readers edit some of its columns in place.
Set `render: input` on each column that should edit:

```yaml
sections:
  - heading: Quote lines
    source: lines
    display: table
    columns:
      - property: description
        render: input
      - property: quantity
        render: input
      - property: unit_price
        render: input
      - property: line_total     # read-only: no render
    totals:
      - property: subtotal
      - property: vat
        label: VAT
      - property: total
        emphasis: true
```

Each editable cell saves on its own, like a field in a properties section. The
save indicator shows in the row's last cell, beside the edit button.

Rules worth knowing:

- **Per column only.** A section's `render:` does not apply to table columns.
  Each column that should edit says `render: input` itself.
- **The ACL still decides.** As with fields, `render: input` cannot grant a
  write. A cell the reader may not write shows its value read-only.
- **A plain property column only.** Config load refuses `render: input` on a
  relation, face or busy column, and on a column with `link:`, because a click
  on the cell would open the link instead of editing it.
- **Not every property type.** Config load also refuses `render: input` on a
  `file` property (edit files on the form) and on a computed, roll-up or
  `external_ref` property, which no reader can write.
- **Table sections only.** `render:` on a list column, a dashboard card column,
  a `nested` level or a side-panel section is a config-load error.
- **Up to 100 rows.** A section with more rows shows every cell read-only. Each
  editable row keeps its own save state, and a section that long is more often
  read than edited.

`totals:` shows properties of the view's entry under the table, as a short
list of label and value. Each entry takes:

| Field      | Type   | Description                                                  |
| ---------- | ------ | ------------------------------------------------------------ |
| `property` | string | A property of the view's entry type. Required.                |
| `label`    | string | Optional. Defaults to the property's label.                   |
| `emphasis` | bool   | Optional. Marks the line that matters most, such as the total. |

The values are not summed on the page. Use a `rollup:` property on the entry
type when a total is computed from the rows (see the schema guide). After a
cell in a section with totals saves, the page reloads the view, so a roll-up
shows its new value. A total the reader may not see, or one that is not set,
is left out rather than shown as zero. `totals:` is valid on `display: table`
sections only.

#### Table sections on a phone

A `display: table` section 480 pixels wide or narrower, as on a phone or in a
narrow detail panel, shows each row as a block instead of a table. The width
that counts is the section's own, not the screen's. The first
column heads the block, beside the edit button. Every other column is a line
with the column name and the value, so the table never scrolls sideways. A
line with no value is left out, unless the reader can fill it in.

Set `primary: false` on a column to leave it out of the block. The first
column always stays. Every other column stays by default; `primary: true`
changes nothing here.

```yaml
sections:
  - heading: Invoices
    source: invoices
    display: table
    columns:
      - {property: invoice_number, link: detail}
      - {property: issued}
      - {property: due, primary: false}   # left out on a phone
      - {property: total}
      - {property: pdf_url}
```

#### Nested and card sections on a phone

A `display: nested` section 480 pixels wide or narrower puts each row's column
values on their own line under the title, where they wrap. A card in a
`display: cards` section shrinks to fit a section narrower than 300 pixels.

### Widget Overrides

By default the widget is chosen from the property's declared type — `boolean`
gets a checkbox, `date` a date picker, an enum a dropdown. Set `widget:` to
choose a different registered widget:

```yaml
fields:
  - property: done
    widget: checkbox     # the payoff case: click to tick, with render: input
  - property: notes
    widget: textarea     # a long string, not a single-line input
```

| Widget         | Accepts                       |
| -------------- | ----------------------------- |
| `text`         | string                        |
| `textarea`     | string                        |
| `number`       | integer, decimal              |
| `checkbox`     | boolean                       |
| `date`         | date                          |
| `datetime`     | datetime                      |
| `select`       | enum, string, custom types    |
| `multi-select` | enum, string (list values)    |
| `rrule`        | rrule                         |
| `file`         | file                          |
| `url`          | string                        |

`url` edits the value in a text input with the URL keyboard, and shows it as
a link. It is the default for a string with `display: {link: true}` in
`schema.yaml` (see the schema guide). Prefer that setting: it applies on
every surface. `widget: url` applies only where a field override applies,
which is a form or an inline-edit section (`render: input`).

Rules worth knowing:

- **Field-level only.** There is no section-wide `widget:`, unlike `render:`.
  A widget is inherently per-property: a section-level one would be a config
  error on every field whose type didn't match, which the author would then
  have to override back field by field.
- **Omitting it changes nothing** — the type default applies exactly as before.
- **A mismatch is a config-load error.** `widget: checkbox` on a `date`
  property fails at startup, naming the property, its type, and what the widget
  does accept.
- **`widget: file` only works on `display: properties`.** Card and list rows
  are not given attachment data, so a file widget there would have nothing to
  show.
- **It pairs with `render:`.** A checkbox you cannot click is just an icon, so
  the interactive case needs `render: input` too.
- **On a property the schema doesn't declare, the override is ignored** and a
  warning is logged at startup. Such a field has no type to validate against.
- **On a state-machine field with `render: input`**, the transition control
  takes precedence and the widget is inert; with `render: display` the widget
  is used.

### Display Modes

| Mode         | Description                                                     |
| ------------ | --------------------------------------------------------------- |
| `properties` | Key-value pairs rendered as a definition list                   |
| `content`    | Markdown body of the entity rendered as HTML                    |
| `table`      | Tabular layout with configurable columns (like a mini-list)     |
| `cards`      | Card layout showing each entity with selected property badges   |
| `list`       | Simple bulleted list of entity titles with optional fields      |
| `nested`     | Two-level parent→child tree; each row expands to its children   |
| `related`    | One row per entity: its title, then its fields as plain text    |

**`properties`** is best for the entry entity's metadata. **`content`** renders the markdown body.
**`table`** works well for collections with many items. **`cards`** provides a visual layout for
smaller collections. **`list`** is the most compact.

#### `related` — rows of linked records

`related` shows each entity as one line: the title, then the section's
`fields` as plain text at the end of the line. It suits records that belong to
the entry, such as owned subtasks (see "Owned Items" in
[schema.md](schema.md)).

```yaml
views:
  task:
    entry:
      type: task
    traverse:
      - from: entry
        follow: subtask
        collect_as: subtasks
    sections:
      - heading: Subtasks
        source: subtasks
        display: related
        fields:
          - property: assignee
          - property: due
```

Each row's anchor is the entity id, so `/entity/task/TASK-1#TASK-7` scrolls
to the row. A row owned by an entity links to its owner's page, anchored at
the row. On the owner's own page that link jumps to the row. Other rows link
to their own page. Empty values and values the principal cannot read are left
out. In a side panel, `related` renders like `list`.

Rows in `list`, `cards`, `table` and `nested` sections carry the same id
anchors.

#### `nested` — parent→child trees

Renders one expandable row per entity in `source:`, with the entities from
`children:` nested underneath. Use it for containment hierarchies —
project → epic → task, or any `has-*` chain.

```yaml
views:
  project:
    entry:
      type: project
    traverse:
      - {from: entry, follow: has-epic, collect_as: epics}
      - {from: epics, follow: has-task, collect_as: work}
    sections:
      - heading: Epics
        source: epics
        display: nested
        children: work
        parent_columns:
          epic:
            - {property: status}
            - {property: owner}
        child_columns:
          task:
            - {property: status}
            - {property: due}
          bug:
            - {property: status}
            - {property: severity}
```

The nesting comes from the **traverse rules**, not from `children:` alone: the
rule that collects the child bucket must walk `from:` the section's `source:`.
That is what associates a task with its own epic, so config load rejects a
`children:` whose rule starts anywhere else — it would render rows with no
children rather than an error.

##### Columns are per level, then per type

`display: nested` does not take the flat `columns:` list the other modes use.
It takes `parent_columns` and `child_columns`, each a map keyed by entity type.
Both axes matter:

- **Per level**, because a group row and a detail row want different things —
  and with a self-referential containment (`project has-project`) the two levels
  are the *same* type, which a type-keyed map alone could not distinguish.
- **Per type**, because a relation may reach several types. `has-task: {to:
  [task, bug]}` is ordinary rela, and a bug wants `severity` where a task wants
  `due`.

A type absent from its level's map renders its title and id only — adding a
type to a relation never breaks an existing view. A column naming a property
the type does not declare is a load error, as is declaring columns for a type
the level can never hold.

##### Sorting is per level too

For the same reason, a nested section takes `parent_sort:` and `child_sort:`
rather than one `sort:` — with two collections at two levels, a single key
could only pick a level by convention. Flat sections (`list`, `table`, `cards`)
take a plain `sort:`. Using the wrong key for the display is a load error, not
a silent no-op.

```yaml
sections:
  - heading: Epics
    source: epics
    display: nested
    children: tasks
    parent_sort:
      - property: status          # declared enum order, e.g. planned before done
    child_sort:
      - property: status
      - property: due
        direction: asc
```

Both take the same shape as a list's `sort:`, and follow the same rules —
declared order for enums, byte-wise text otherwise (see
[Sort Configuration](#sort-configuration)).

**Sorting happens before the row caps.** A nested section emits at most 2000
rows in total and at most 25 children per parent, so without a sort the rows
that survive are whichever the traversal reached first. With one, they are the
top-sorted rows — which is usually the point of asking for a sort at all.

A section that declares no sort keeps the order the traversal produced, so
adding these keys changes nothing until you use them.

##### Other behaviours

- Children render in traversal order unless the section declares `child_sort:`
  (see above); parents likewise honour `parent_sort:`.
- `recursive: true` on the children's traverse rule is refused: this mode renders
  exactly two levels, and the recursive walk does not record which parent each
  node came from.
- Rows are expanded by default, and large trees are capped. A row whose children
  were withheld reports `hasMoreChildren` with the true `childCount`, and the
  section sets `truncated` — so a capped row is never mistaken for a childless
  one.
- Values render through the same widgets every other surface uses, so an enum
  arrives as a coloured badge and a date is formatted.
- Rows carry no markdown body, like `table` and unlike `cards`.
- Not available in a form's `side_panel:`, which has no wire field for a tree.

## Entity Views

`entity_views` sets per-type options for an entity's page. The page itself,
`/entity/<type>/<id>`, shows the [view](#views) whose `entry.type` is the type,
or a generated default view when there is none. It opens when a user clicks an
entity reference anywhere in the data-entry app (a list row, a custom view's
`display: list` section, a card, a table cell).

```yaml
entity_views:
  ticket:
    mentioned_by_hide_id: true
  decision:
    mentioned_by_panel: false
```

### Fields

| Field         | Type    | Description                                                       |
| ------------- | ------- | ----------------------------------------------------------------- |
| `duplicate`   | mapping | Narrows what a duplicate of this type copies — see below |
| `mentioned_by_panel` | bool | `false` hides the built-in "Mentioned by" panel on this type's page |
| `mentioned_by_hide_id` | bool | `true` leaves the entity ID off the rows of that panel |
| `change_log` | mapping | Shapes the Changes tab of this type's page — see below |

An entry may carry any of these fields. An entry that declares none is a
load error, since it configures nothing. The former `detail_view` field is
removed: the `views-by-entity-type` migration strips it when the config loads,
and drops an entry that is left empty.

The "Mentioned by" panel lists the entities whose body mentions the one on the
page. It is shown by default. It is hidden when `mentioned_by_panel` is
`false`, and when the type's view collects backlinks itself through a
[`mentioned_by` step](#backlinks-mentioned_by).

#### Change log

`change_log` shapes the Changes tab on this type's entity page. The server
applies it to `GET /api/v1/_changes/<type>/<id>`, so every client gets the
same list.

```yaml
entity_views:
  ticket:
    change_log:
      combine_within: 10m
      hide_properties: [sync_hash]
      hide_system: true
      show_values: true
```

| Field | Type | Description |
| ----- | ---- | ----------- |
| `combine_within` | duration | Combines consecutive updates by the same person, tool and trigger into one entry while the entry spans at most this long. From `1s` to `24h`; empty or `0` combines nothing. |
| `hide_properties` | list | Leaves these properties out of update entries. An update that changed only these properties, and not the text, is left out. |
| `hide_system` | bool | Leaves out changes by `system:*` and `integration:*` identities and by the identity provider webhook. |
| `show_values` | bool | Shows the old and new value of each changed property. Default `true`. |

A combined entry carries `count`, `first_seq` and `first_time`, and lists
every property its updates changed. A combined property shows the value
before the first update and after the last one. An entry carries
`content_changed: true` when one of its updates changed the text (the body)
of the entity. The text itself is not in the list.

Values are kept at write time, beside the audit record, on the SQLite and
PostgreSQL backends; see [the audit log guide](audit-log.md). A property
shows its values only when the reader may see its past values on every row
of the type. Otherwise the entry names the property without values, or
leaves it out where the reader may not see it at all.

These settings only leave changes out or combine them. They are not access
control: the global audit view and `/api/v1/_audit` still show every record.

#### Mentions after a rename

A rename or a type conversion that gives an entity a new id keeps the
mentions of its old id working. How depends on the storage backend:

- **Files (the default backend):** the rename rewrites every entity body
  that mentions the old id, so the files name the new id. Each rewritten
  body is recorded in the audit log as an update caused by the rename, and
  shows up in version control like any other edit. The rewrite does not
  reach:
  - relation bodies;
  - deleted entities;
  - a body that mentions more ids than the mention index keeps;
  - a mention of the old id that is added after the rename.

  If a body cannot be rewritten, the rename still succeeds and the server
  logs a warning.
- **SQLite and PostgreSQL:** the rename leaves the bodies as they are. The
  old id is retired: it points at the new id, and no new entity can take it.
  A mention of the old id, written before or after the rename, links to the
  entity and counts as one of its backlinks. The new id stays reserved too,
  even after its entity is deleted, so an unrelated entity cannot inherit
  those mentions. Renaming the entity back onto its old id is allowed and
  ends the retirement.

  A link to the old id's page also keeps working. Opening it takes the
  reader to the entity's page under its new id. For API clients, a read of
  the old id (`GET /api/v1/_views/{type}/{id}` or
  `GET /api/v1/{plural}/{id}`) answers `307 Temporary Redirect`, with a
  `Location` relative to the request that keeps its query, and
  `Cache-Control: no-store`. The redirect is temporary because it depends on
  who asks and can change after another rename. This happens only when the
  reader may read the entity. Anyone else gets the same answer as
  for an id that never existed. A write to the old id is not redirected and
  answers not found.

### Duplicating an entity

The entity detail page offers a **Duplicate** action for every type you may
create. It opens a dialog listing the entity's relation types in both
directions with a checkbox each, then a create form prefilled from the source.
Nothing is written until you submit, so you can edit the copy — in particular a
`unique:` title that would otherwise collide — before it exists.

By default the copy carries every property you can see, plus the markdown body.
To narrow that, name the properties to carry:

```yaml
entity_views:
  invoice:
    duplicate:
      properties: [customer, currency, line_items]
```

A property outside the list is not blanked; it takes its normal default from
the schema or the template. Omit the `duplicate:` block to carry everything;
an empty `properties:` list is refused at load, because omitting the block is
already how a type opts out of narrowing.

The list narrows **properties only** — the markdown body always carries. There
is no way to exclude it, so a type whose body you would not want copied should
not be narrowed but reconsidered: the user can clear the body in the create form
before submitting.

Three kinds of property never carry, whatever you configure, because copying
them produces a broken record rather than a narrower one:

- **Attachments** (`file` properties). The bytes are stored under the source
  entity's id, so the copy would point at a file that is not its own.
- **State-machine properties.** Creating an entity is an *entry*, not a
  transition, so the copy starts at the state machine's initial value rather
  than wherever the source had reached.
- **Properties hidden from you** by field-level `visible:` rules. You never
  received the value, so the copy cannot carry it.

The dialog names anything it could not copy, so an incomplete duplicate is
always visible as one.

Relations follow the checkboxes: outgoing types are selected by default, and
incoming ones ("something else points at me") are offered but not preselected.
Only relations whose other end you may read are listed, so the counts shown are
per-viewer and may be lower than the raw graph.

### Using a conversion in the web app

When the schema declares a conversion for the entity's type and the caller has
the source type's `convert:` ACL grant, the detail page offers the configured
conversion. One allowed conversion is a button with its label. Several are one
**Convert** menu that lists each conversion.

When the header actions do not fit beside the title, the page keeps the
commands, the header create menu and **Edit** in the row. Every other action,
including History, Export, Duplicate, Delete and the conversions, moves into the
"⋯" menu. The title keeps a minimum width, and button labels do not wrap.

The conversion form asks for the destination fields the mapping does not
fill. Each field uses the widget, label and order of the destination type's
create form; a field that form leaves out gets the default widget for its
property type. Required fields come first. The other fields sit under
**More fields**, which opens when one of them has an error. A required field
stays in the form even when the create form hides it. File properties are not
in the form: they are set on the new entity after the conversion. When the
mapping does not set the body, the form edits it in the same markdown editor
as the entity form. Its preview lists relations that will
be remapped or dropped; the user confirms before saving. The form has two
steps: **Review** runs the preview, and when it passes the button changes to
**Convert**, which saves. A refused preview or conversion shows its error in the
form, which stays open. The client selects a
configured conversion by name and cannot supply its own field or relation map.

The conversion changes the entity type and id, while preserving comments,
history lineage and aliases for old links. It reuses the rename history and
reference rewriting behavior. See [conversion definitions](schema.md#declaring-entity-conversions)
for the operator mapping syntax and face limitations.

After the preview passes, the form shows where each face's comments go. Comments
and history move with the entity, so everyone who can read the new type and
face can read those comments. The history timeline of the new entity lists only
versions of its new type and face; the conversion version names the old id.

### Entity header buttons (`header_buttons`)

The header of an entity page shows built-in buttons next to Edit and Delete.
The `header_buttons:` block hides two of them:

| Key           | Button                                                         |
| ------------- | -------------------------------------------------------------- |
| `history`     | **History**, and the **Changes** list of audit records.        |
| `add_to_pile` | **Add to pile**: the menu that adds the entity to a [pile](#piles). |

Each key takes the same values as a dashboard's
[`validation:`](#hiding-the-validation-card-validation): `true` (the
default), `false`, or `{permission: <name>}`.

```yaml
header_buttons:
  history:
    permission: staff.manage   # only staff see History
  add_to_pile: false           # nobody sees Add to pile
```

The setting applies to the desktop header row and to the overflow menu on a
phone. It does not affect:

- the pile buttons of [`piles.toggles`](#configuring-piles), which you
  configure separately;
- **Remove from pile**, shown while you step through a pile;
- "Add to pile" on lists and search results; see
  [`list_buttons`](#list-and-search-buttons-list_buttons).

A key can only hide a button. History still needs a deployment with version
history (PostgreSQL or SQLite) and at least one recorded version of the face
on screen, and Add to pile still needs piles to be available to the reader.
The history page names the entity by its title.

**This is a UX filter, not an access control.** A hidden History button does
not stop anyone from opening `/history/...` or calling `/api/v1/_history` or
`/api/v1/_changes`.
Those keep their own ACL, as the pile endpoints do. `/api/v1/_config` serves
the block to every principal, and `/api/v1/_sidebar` serves the result for the
current principal as `header_buttons: {history, add_to_pile}`. With no
`acl.yaml`, and under `--read-only`, a gated button shows.

### List and search buttons (`list_buttons`)

A list offers **Add to pile** in the bar that appears when you select rows,
and search results offer **Add results to pile**. The `list_buttons:` block
hides them:

| Key           | Button                                                         |
| ------------- | -------------------------------------------------------------- |
| `add_to_pile` | **Add to pile** on lists and search results.                   |

The key takes the same values as [`header_buttons`](#entity-header-buttons-header_buttons):
`true` (the default), `false`, or `{permission: <name>}`.

```yaml
list_buttons:
  add_to_pile:
    permission: staff.manage   # only staff add list rows to a pile
```

A list shows selection checkboxes only when the reader can do something with
a selection: a configured bulk action, a row the reader may delete, or Add to
pile. So in a portal where customers have no bulk actions and may not delete,
`add_to_pile: false` also removes the checkboxes.

Like `header_buttons`, this is a UX filter, not an access control. The pile
endpoints keep their own ACL. `/api/v1/_config` serves the block to every
principal, and `/api/v1/_sidebar` serves the result for the current principal
as `list_buttons: {add_to_pile}`. With no `acl.yaml`, and under `--read-only`,
a gated button shows.

### Entity page panels (`entity_panels`)

An entity page shows a **Flows** panel with the flow runs on the entity and
the flows the reader may start there. The `entity_panels:` block hides it:

| Key         | Panel                                                    |
| ----------- | -------------------------------------------------------- |
| `flow_runs` | **Flows**: the runs on the entity and the Start buttons. |

The key takes the same values as [`header_buttons`](#entity-header-buttons-header_buttons):
`true` (the default), `false`, or `{permission: <name>}`. Grant the
permission to a role in `acl.yaml` to show the panel to that role only.

The block can also sit on a space. It then applies to entity pages opened in
that space, on top of the top-level block. A panel shows only when neither
block hides it.

```yaml
entity_panels:
  flow_runs:
    permission: staff          # only staff see the Flows panel

spaces:
  - id: portal
    label: Portal
    entity_panels:
      flow_runs: false         # nobody sees it in the portal
```

Unlike the buttons, the server also withholds a hidden panel. Where the panel
is hidden, `GET /api/v1/_flows/runs?subject=` answers no runs and no flows to
start; the SPA sends the space of the page as `space=`. A space is not a
security boundary, so use the permission form to keep the panel from a role.
The runs themselves keep their own access rules (see "Who can read a run"
in the [flows guide](flows.md)): the run list, a run page and the Flow tasks
page are not affected.

### How navigation resolves

For each clickable entity reference, the SPA picks the destination URL using
the following priority:

1. A column-level `link:` on a list (server-resolved, e.g. `link: detail` or
   `link: document/<name>`).
2. The entity's page, `/entity/<type>/<id>`. It shows the view whose
   `entry.type` is the type, or a generated default view when there is none.

This means you only configure the destination *once* per entity type, and
every consumer (lists, view sections, table rows) routes consistently.

### Migration from `detail_view`

Earlier versions named a detail view with `detail_view`, on a list or under
`entity_views.<type>`. Both are removed. The `views-by-entity-type` migration
keys each view by its `entry.type` and strips every `detail_view`. It runs when
the config loads, and `rela migrate` writes the result to the file. If two
views have the same `entry.type`, the migration stops: keep one view per type
by hand and run `rela migrate` again.

## Dashboard

The dashboard is an optional overview page that displays a grid of cards. A card takes its rows
from a configured [list](#lists) (`list:`) or from a search query (`query:`), and renders them as a
count, a property breakdown, a mini-table, a matrix or a ratio. Matrix and ratio cards need
`list:`. The query syntax is the same as the search page: `type:`, `prop:`, `status:`, and free
text.

### Basic Dashboard

```yaml
dashboard:
  title: "Dashboard"
  description: "Project overview"
  cards:
    - title: "Open Tickets"
      query: "type:ticket status:open"
      display: count

    - title: "By Priority"
      query: "type:ticket"
      display: breakdown
      group_by: priority

    - title: "Critical Issues"
      query: "type:ticket prop:priority=critical"
      display: table
      columns:
        - property: title
          label: "Title"
          link: detail
        - property: status
          label: "Status"
        - property: assignee
          label: "Assignee"
      sort:
        - property: status
          direction: asc
      limit: 10
```

### Dashboard Fields

| Field         | Type   | Description                            |
| ------------- | ------ | -------------------------------------- |
| `title`       | string | Page heading                           |
| `description` | string | Subtitle shown below the heading       |
| `cards`       | list   | Card definitions                       |
| `entity_type` | string | Named dashboards only: makes it an [entity dashboard](#entity-dashboards) |
| `validation`  | toggle | Shows or hides the [validation card](#hiding-the-validation-card-validation). Default: shown |

### Card Options

| Field        | Type   | Description                                                                 |
| ------------ | ------ | --------------------------------------------------------------------------- |
| `title`      | string | Card heading                                                                |
| `list`       | string | A list under `lists:` that supplies the rows. Set `list` or `query`, not both |
| `query`      | string | Search query (same syntax as the search page)                               |
| `display`    | string | `count`, `breakdown`, `table`, `matrix`, `ratio`, `sum`, `avg`, `min` or `max` |
| `property`   | string | `sum`, `avg`, `min`, `max`: the property to fold over the list's rows        |
| `group_by`   | string | Property to group by (`breakdown`, and optionally `ratio`)                  |
| `columns`    | list or string | `table`: column definitions, same format as list columns. `matrix`: the property along the top |
| `sort`       | list   | Sort order (`table` mode only), the same list as a list's `sort:`           |
| `limit`      | int    | Maximum rows to display (`table` mode only; at most 100 for a list card)    |
| `rows`       | string | `matrix`: the property down the side                                        |
| `tone_by`    | string | `matrix`: the enum property that colours a cell                             |
| `colors`     | map    | `matrix`: a colour per `tone_by` value                                      |
| `rows_label` / `columns_label` | string | `matrix`: the axis title; default the property's label, else its name |
| `rows_order` / `columns_order` | string | `matrix`: `asc` (default) or `desc`                         |
| `match`      | string | `ratio`: the query scope on the list's type that counts as matched          |
| `width`      | string | `normal` (default), `wide` or `full`: how much of the row the card takes    |
| `hide_empty` | bool   | Leave the card out when its list or query has no rows for the reader. Not on a `line` card |
| `permission` | string | Hide this card from principals who do not hold the named ACL permission     |
| `scope`      | map    | On an [entity dashboard](#entity-dashboards): `{ relation, direction }` from the entity to the card's rows, or `{ along, max_depth }` ([rows along a path](#rows-along-a-path)) |

### Hiding an empty card (`hide_empty:`)

Set `hide_empty: true` to leave a card off the dashboard when its list or
query has no rows for the person viewing it. Use it for a card that only
matters when there is something to do, such as open invoices on a customer
portal. A card that fails to load still shows, with its error, so a failure
does not look like "nothing to show". A `line` card has no rows, so rela
refuses `hide_empty` on it when the config loads. Like `permission:`, this
only tidies the dashboard; the rows are access-checked either way.

```yaml
dashboard:
  cards:
    - title: Open invoices
      list: open_invoices
      display: table
      columns: [{property: invoice_number}, {property: total}]
      hide_empty: true
```

### Cards from a list (`list:`)

A card with `list:` counts the rows of that list, exactly as the list page
shows them to the person viewing the dashboard. It inherits the list's entity
type, `filters:`, `condition:`, `query_scope:` and world. The card's link
opens the list, and a page opened in a [world](#worlds-in-the-web-app-and-api) counts in that world.

```yaml
lists:
  open-risks:
    entity_type: risk
    filters:
      - property: status
        value: open

dashboard:
  cards:
    - title: "Open risks"
      list: open-risks
      display: count
    - title: "By priority"
      list: open-risks
      display: breakdown
      group_by: priority
```

The server computes a list card. It reads only the rows the viewer may read,
hides property values the viewer may not see, and only then counts. A row whose
grouping value is hidden from the viewer is left out of that grouping, and the
card says that some values are hidden. The value is computed for each request
and is never shared between users. The SPA fetches it from
`/api/v1/_dashboard/card?name=<dashboard>&card=<index>`, where `index` is the
card's position in the dashboard's `cards:` list.

`group_by:` must name a single-valued property. A table card's `columns:` and
`sort:` must name properties of the list's type, and its `limit:` is at most
100. If one card fails to load, for example because its list filters on a
property hidden from the viewer, only that tile says so.

A card with `query:` works as before: the browser runs the query on the search
page's API and counts the results.

### Matrix cards (`display: matrix`)

A matrix counts the list's rows by two properties: `rows:` down the side and
`columns:` along the top. Each property must be a single-valued enum or an
integer. A risk heat map is the typical use:

```yaml
dashboard:
  cards:
    - title: "Risk heat map"
      list: open-risks
      display: matrix
      rows: impact
      rows_order: desc
      columns: likelihood
      columns_label: Likelihood
      tone_by: rating
      colors:
        low: success
        medium: orange/500
        high: error
```

- An enum axis shows every declared value, in declared order, even when no row
  has it.
- An integer axis with a [declared range](schema.md#integer-ranges-min-and-max)
  (`min:` and `max:` in the schema) shows every value in that range, even when
  no row has it. A range wider than 50 values is a configuration error.
- An integer axis without a declared range shows every whole number from the
  lowest to the highest value that occurs, so there are no gaps in the grid.
  With only `min:` or only `max:` declared, that end is the bound and the other
  end follows the rows.
- If that span is wider than 50 values, for example because of one outlier,
  the axis shows only the values that occur. It shows at most 50 of them,
  starting from the end shown first, and the card says when values are left
  out.
- A row is not placed in a cell when it has no value for an axis, a value the
  enum does not declare, a value outside the declared range, or a value on an
  integer axis that is not a whole number. The card shows how many rows that
  is.
- The card shows a title for each axis: the column title above the column
  values and the row title beside the row values. A title is the property's
  `label:` in the schema, else its name. `rows_label:` and `columns_label:`
  override it.
- `rows_order: desc` and `columns_order: desc` reverse an axis. For an integer
  the highest value comes first; for an enum the last declared value does. Use
  `rows_order: desc` to put the highest impact at the top of a risk matrix.
  The default is `asc`.
- The grid grows with the card, up to about 72 pixels per column, so a wide
  card shows larger cells.
- `tone_by` names an enum property. A cell takes the colour of the most severe
  `tone_by` value among its rows. The last declared value is the most severe.
- `colors` maps a `tone_by` value to a tone (`success`, `warning`, `error`,
  `info`, `new`) or to a [palette colour](#color-names) such as `red/700`. A value
  that `colors` does not name takes its colour from `styles:`. A value with
  neither leaves the cell neutral.
- Without `tone_by`, a cell is shaded by its count.
- Empty cells stay neutral. Clicking a cell opens the list filtered on both
  values.
- A row whose `tone_by` value is hidden from the viewer still counts, but does
  not colour its cell.

### Ratio cards (`display: ratio`)

A ratio shows how many of the list's rows a [query scope](schema.md#query-scopes)
admits, as `matched / total (pct)`. `match:` names the scope on the list's
entity type; `all` is refused, because it would always read 100%. Add
`group_by:` to show the ratio for each value of a property.

```yaml
dashboard:
  cards:
    - title: "Controls with evidence"
      list: controls
      display: ratio
      match: has-evidence
      group_by: status
```

### Total cards (`display: sum`, `avg`, `min`, `max`)

A total card folds one property over the rows of its list into one value.
It needs `list:` and `property:`.

```yaml
dashboard:
  cards:
    - title: "Total cost"
      list: open-projects
      display: sum
      property: cost_cents
```

- `sum` and `avg` take an `integer` or `decimal` property. A sum is exact; an
  average shows at least two digits after the point.
- `min` and `max` take an `integer`, `decimal`, `date` or `datetime`
  property, and pick the value the list's sort puts first or last.
- The property can be a [roll-up](schema.md#roll-up-properties).
- A row without a value is left out. A row whose value is hidden from the
  viewer is left out too, and the card says that some values are hidden.

### Line cards (`display: line`)

A line card draws a trend over [records](records.md): one line per owner
entity, one point per time bucket. It reads
`/api/v1/_records/{type}/_aggregate`, so it takes `records:` instead of
`list:` or `query:`.

```yaml
dashboard:
  cards:
    - title: "Control coverage"
      display: line
      width: wide
      records:
        type: measurement
        field: value
        owners: [MET-control-coverage]
        bucket: month
        range: 2y
        stat: latest
```

| Key | Meaning |
| --- | --- |
| `type` | The record type. Required. |
| `owners` | The owner entities, one line each, at most 8, each named once. Required. |
| `field` | The `integer` or `decimal` field to plot. Required unless `stat` is `count`. |
| `bucket` | `hour`, `day`, `week` or `month`. Default `month`. |
| `range` | How far back to plot, such as `90d`, `12w` or `2y`. The start moves back to the start of its bucket, so the first bucket is a whole period. Default: every stored row. |
| `stat` | `latest`, `avg`, `sum`, `min`, `max` or `count` per bucket. Default `latest`. |

- A line card takes only `title`, `display`, `width`, `permission` and
  `records`. It is not allowed on an entity dashboard.
- The aggregate folds only the owners the viewer can read. An owner the
  viewer cannot read gets no line and no legend entry. When the viewer can
  read none of the owners, the card shows no data.
- Each owner keeps the colour of its place in `owners:`, so a hidden owner
  does not change the colours of the others.
- Buckets are UTC periods, and the labels show them in UTC. A week starts
  on Monday.
- A bucket without rows has no value, so the line breaks there rather than
  joining its neighbours.
- Hover the chart, or focus it and use the arrow keys, to read every line's
  value in a bucket. "Show as a table" lists all values.

[Records](records.md#trend-charts) describes how a scheduled task captures
the values, and how to set the read rule on the owner.

### Card width (`width`)

Every card takes one cell of the dashboard grid. A matrix, a table with
several columns or a long breakdown can take more room with `width:`:

| Value    | Width                                                          |
| -------- | -------------------------------------------------------------- |
| `normal` | One cell. This is the default.                                 |
| `wide`   | Two columns. On a grid with fewer columns, the whole row.      |
| `full`   | The whole row.                                                 |

```yaml
dashboard:
  cards:
    - title: "Risk heat map"
      list: open-risks
      display: matrix
      rows: impact
      columns: likelihood
      width: wide
    - title: "Open risks"
      list: open-risks
      display: table
      columns:
        - property: title
        - property: owner
        - property: due
      width: full
```

`width` works on list cards and query cards alike. Any other value, such as a
column count (`width: 2`), fails config load.

The number of columns follows the width of the screen, so `width` names a size
rather than a column count. On a phone (a screen 480 pixels wide or less),
every card takes the whole row, whatever its `width`, and a table card shows
each row as a stack of column names and values, so it never scrolls sideways.
A long value without spaces, such as an email address, wraps within its line.
At every width, a short value of one word, such as an invoice number, stays on
one line instead of breaking at a hyphen.
Cards have no height
setting: a card grows to fit its content, and the cards in one row share the
height of the tallest.

Cards appear in the order of `cards:`, which is also the order a keyboard and a
screen reader follow. The grid does not move a later card up to fill a hole. A
`wide` card that does not fit at the end of a row starts the next row and
leaves one cell empty, and a `full` card always starts a new row. To avoid
holes, put wide cards at the start of a row, for example first, or after a
number of normal cards that fills a row.

### Editing list cards in Configure

The Configure space edits query cards only. Write `list:`, matrix and ratio
cards in `app.yaml`. The Configure space does not edit `width` either;
editing a card there keeps the width it has.

### Hiding cards a user cannot use (`permission`)

A card carrying a `permission:` is omitted from the dashboard for principals
who do not hold it:

```yaml
dashboard:
  cards:
    - title: "Open Tickets"        # everyone sees this
      query: "type:ticket status:open"
      display: count

    - title: "Audit Log"           # only holders of admin:read
      query: "type:audit-entry"
      display: table
      permission: admin:read
      columns:
        - property: title
```

**This is a UX filter, not an access control.** Card data already flows through
the ACL-scoped search and list paths, so a principal who cannot read the matching
entities already sees a card reading `0` or an empty table — `permission:`
just stops rendering that useless tile. Hiding a card grants and revokes
nothing: its query typed into the search page returns exactly the rows it
always did. Nor does it conceal configuration — `/api/v1/_config` still serves
the whole `dashboard:` block, `permission:` values included, to every
principal. Only `/api/v1/_dashboard` is filtered.

With no `acl.yaml`, and under `--read-only`, gated cards are **shown**: neither
configures a permission model, so there is nothing to check. (`--read-only`
restricts writes only; hiding read surfaces there would hide them from
everyone, since the flag carries no identity.)

When every card is filtered out, the dashboard renders an empty state — the
same one shown when no cards are configured at all.

> **Gotcha: permission names are not validated.** A typo like `admin:raed`
> yields a card **nobody can see**, with no error and no warning at startup.
> If a card has vanished, check it against the `permissions:` list on your
> roles in `acl.yaml` first. This applies equally to `permission:` on
> commands, documents, and navigation entries.

### Hiding the validation card (`validation`)

Below its cards, the dashboard shows a validation card. It counts the errors
and warnings of the project-wide analysis and links to the Analysis page.
That suits a team that maintains the data. It does not suit a customer
portal, where the reader cannot act on those findings.

Set `validation:` on a dashboard to change this. It takes one of three values:

| Value                     | Effect                                                 |
| ------------------------- | ------------------------------------------------------ |
| `true`                    | The card shows. This is the default.                   |
| `false`                   | The card never shows.                                  |
| `{permission: <name>}`    | The card shows only to holders of that permission.     |

```yaml
dashboard:
  title: "Overview"
  validation:
    permission: staff.manage   # only staff see the validation card
  cards: [...]

dashboards:
  portal:
    title: "My account"
    validation: false          # customers never see it here
    cards: [...]
```

Each dashboard has its own setting, so a space whose `home:` opens a named
dashboard can show or hide the card for that space alone.

A hidden card also skips its call to the analysis endpoint.

**This is a UX filter, not an access control.** The permission gate works like
a card's [`permission:`](#hiding-cards-a-user-cannot-use-permission): it keeps
an element that a reader cannot use out of the way. It does not protect the
analysis. The Analysis page and `/api/v1/_analyze` keep their own gate, and
`/api/v1/_config` serves the `validation:` value to every principal. With no
`acl.yaml`, and under `--read-only`, a gated card shows.

An entity dashboard never shows the validation card, because the card covers
the whole project. Setting `validation: false` or a permission on an entity
dashboard is a configuration error.

### Named dashboards (`dashboards`)

A project can have more dashboards than the default one. Each space can then
open on its own, for example a sales pipeline in a CRM space. Declare them
under `dashboards:`, keyed by name. Each entry has the same fields as
`dashboard:`, cards and `permission:` included:

```yaml
dashboard:                 # the default dashboard, at /dashboard
  title: "Overview"
  cards: [...]

dashboards:
  sales:                   # at /dashboard/sales
    title: "Pipeline"
    cards:
      - title: "Open deals"
        query: "type:deal status:open"
        display: count
```

Open a named dashboard by writing its name where `dashboard: true` is
accepted: a [navigation entry](#navigation), a [page tab](#pages), a space
[`home:`](#spaces) and a command's [`available_on:`](#visibility-rules-available_on).

```yaml
spaces:
  - id: crm
    label: CRM
    home: { dashboard: sales }
    navigation:
      - label: Pipeline
        dashboard: sales
```

The rules:

- `dashboard:` and `dashboards:` can be used together. `dashboard:` stays the
  default dashboard, and `dashboard: true` keeps opening it.
- The name `default` is reserved. `dashboards:` may not declare it, and
  `dashboard: default` means the same as `dashboard: true`.
- A name starts with a lowercase letter, followed by up to 31 lowercase
  letters, digits, `_` or `-`. It is part of the URL.
- A name that `dashboards:` does not declare is a config error, for example
  `navigation: references unknown dashboard "sales" (known: ops)`.
- `dashboard: true` without a `dashboard:` block shows an empty dashboard, as
  before.
- An unquoted `yes`, `no`, `on`, `off`, `y` or `n` is refused, because it
  reads as a boolean in older YAML. A block scalar (`|` or `>`) counts as
  unquoted. Quote the value, or tag it `!!str`, to use it as a name.

A named dashboard opens at `/dashboard/<name>`, and inside a space at
`/s/<space>/dashboard/<name>`. Its sidebar entry is highlighted while it is
open. The API serves it at `/api/v1/_dashboard?name=<name>`; without `name`
the default dashboard is served. An unknown name returns 404 with the error
type `dashboard_not_found`, and the page shows "Dashboard not found".

A command's `available_on: { dashboard: ... }` scope applies to the commands
API, `/api/v1/_commands?page_type=dashboard&qualifier=<name>`. A command
with `dashboard: sales` matches only the `sales` dashboard, and one with
`dashboard: true` only the default dashboard (an empty qualifier, or
`default`). Unscoped `global` commands match every dashboard. The dashboard
page itself does not list commands.

In the Configure space, the Dashboard screen edits the default dashboard and
every named one; pick a dashboard at the top of the screen. Adding or renaming
a named dashboard is done in `app.yaml`.

#### Entity dashboards

An entity dashboard counts for one entity, for example the risks and measures
of one DPIA. Give a named dashboard an `entity_type:`, and give each card a
`scope:` that says how the entity reaches the card's rows:

```yaml
dashboards:
  dpia_figures:
    title: "DPIA figures"
    entity_type: dpia
    cards:
      - title: "Risks"
        list: risks
        display: breakdown
        group_by: level
        scope: { relation: has-risk, direction: outgoing }
      - title: "Open measures"
        list: open_measures
        display: count
        scope: { relation: mitigated-by, direction: outgoing }
```

The rules:

- Every card needs `list:` and a `scope:` with a `relation`. `direction` works
  as on an [entity page](#entity-pages) tab, and may be left out when the
  relation connects the two types one way only. `scope: root` is not allowed
  on a card.
- The dashboard is shown only as a `scope: root` tab of an entity page of
  that type. It cannot be a navigation entry or a space `home:`.
- `entity_type:` is not allowed on the default `dashboard:`. A card `scope:`
  is not allowed on a dashboard without `entity_type:`.
- A card counts the rows of its list that the user may read, and then keeps
  the ones the entity reaches. The count and the breakdown are computed from
  those rows only, so a row the user may not read is never counted.
- A card has no link to its list, because the list would show every row of
  the type. The validation card is not shown.

The API takes the entity as `anchor`:
`/api/v1/_dashboard/card?name=<dashboard>&card=<index>&anchor=<id>`. A card
of an entity dashboard without exactly one `anchor` returns 400 with the error
type `anchor_required`. An `anchor` on another dashboard returns 400 with
`anchor_not_allowed`. An entity the user may not read returns the same 404 as
an entity that does not exist.

### Display Modes

**`count`** shows a single large number — the count of entities matching the query. Use this for
quick status indicators like "5 open tickets" or "3 overdue items".

**`breakdown`** groups matching entities by a property and shows each value with a count and a
horizontal bar. When the property is an enum or custom type, each value shows as a badge with its
authored label, and the badge and the bar take the value's colour from `styles`. A value without a
style gets a grey badge and the accent-coloured bar. For example, grouping by `status` shows
"Open: 2, In progress: 1, Closed: 1" with coloured bars.

The groups follow the order the enum declares its values, so a breakdown by a status or a pipeline
stage reads in that order. Values the enum does not declare come next, most frequent first, and
entities without a value come last as "Unknown". A property that is not an enum is ordered by count,
most frequent first. A `list:` card and a `query:` card order their groups the same way. A
`query:` card whose rows have several entity types also orders by count, because the types may
declare different values. A row whose grouping value is hidden from the viewer is left out, and the
card says that some values are hidden.

**`table`** shows matching entities as a compact table. It supports the same `columns` format as
list definitions (with `property`, `label`, `sortable`, `link`), plus `sort` and `limit` to control
ordering and row count. Cells render as they do in a list: an enum value is a badge with its label
and style, an integer or decimal property with `display: {currency: ...}` is an amount, and a date is formatted
in the reader's locale. A table card with several columns usually needs `width: wide` or
`width: full` (see [Card width](#card-width-width)).

### Query Syntax

Cards use the same search query syntax available on the search page:

| Syntax                   | Example                           | Description                      |
| ------------------------ | --------------------------------- | -------------------------------- |
| `type:<entity_type>`     | `type:ticket`                     | Filter by entity type            |
| `type:<a>,<b>`           | `type:ticket,category`            | Multiple entity types            |
| `status:<value>`         | `status:open`                     | Shortcut for `prop:status=value` |
| `prop:<name>=<value>`    | `prop:priority=critical`          | Property equals value            |
| `prop:<name>!=<value>`   | `prop:assignee!=`                 | Property not equal               |
| `prop:<name>=~<regex>`   | `prop:title=~auth.*`              | Regex match                      |
| `prop:<name><<value>`    | `prop:due_date<2025-06-01`        | Less than (dates, numbers)       |
| `sort:<property>`        | `sort:priority`                   | Sort ascending by property       |
| `sort:<property>:desc`   | `sort:priority:desc`              | Sort descending by property      |
| `sort:id` / `sort:modified` | `sort:modified:desc`           | Sort by ID or modification time  |
| free text                | `authentication`                  | Substring match across all fields|
| `"quoted phrase"`        | `"REST API"`                      | Exact phrase match               |

Multiple terms are combined with AND logic. For example,
`type:ticket status:open prop:priority=critical` matches tickets that are both open and critical.

Every query card includes a link icon that opens the same query on the search page for further
exploration. A list card's link opens its list.

## Next actions

An optional advisory layer: operator-declared rules that derive **one**
suggested follow-up from graph state and surface it in the UI.

It is deliberately **not** a task queue:

- **Advisory.** A hint, not a demand — things a user *could* do, not *should*.
  That is what separates it from `analyze`, which has an opinion about
  correctness.
- **One at a time.** Never a list. The aim is a companion that does not
  overload, and there is no "show me all 12" surface to grow into.
- **Good, not optimal.** Surfacing one of several good next actions is the
  goal; avoiding a bad one is the bar.

### Bands

Bands are your priority vocabulary. Declare them in order — **list order is
priority order**, highest first — and every source names one:

```yaml
next_action_bands:
  - id: blocking
    label: "Someone is waiting"
    prominence: banner
  - id: stalled
    prominence: notice
  - id: ambient
    label: "Nothing owed"
    prominence: statusbar
```

Bands rather than numeric priorities because per-source numbers do not
compose: one source returning 90 and another returning 7 on a different scale
is arbitrary ordering wearing the costume of ranking. With bands, "why is this
on top?" always has a one-sentence answer.

The engine evaluates bands in order and **stops at the first one with
something to say**, so a typical page runs one or two queries rather than all
of them.

#### Prominence

How much a band interrupts. The levels differ in what the user must do to
clear it, not in decoration:

| Value | Behaviour | Use for |
|-------|-----------|---------|
| `banner` | A bordered, accented block at the top of the page. Must be dealt with. | Onboarding; work someone else is blocked on |
| `notice` | One quiet line in the same position. Easy to read past. | Worth saying once a visit, no urgency |
| `statusbar` | A chip in the status bar; click to expand. You must go looking. | Ongoing minor stuff — true most of the time, urgent none of it |

`statusbar` is the **default**: a band that has not declared a prominence has
not earned the top of the page.

### Sources

A source is one rule. Sources are independent — none knows the others exist —
so adding a rule is adding a source, and a bad source can be deleted without
perturbing the rest.

```yaml
next_actions:
  # Fires only on an empty graph: the first-run case, which no
  # entity-shaped source can express.
  first-run:
    band: blocking
    count: "client == 0"
    suggest: "Nothing here yet. Add your first client?"
    actions:
      - navigate: "/form/client"
        label: "Add a client"

  # The common shape: a query plus a message.
  stale-proposal:
    band: stalled
    query: "type:proposal prop:status=sent"
    suggest: "{title} has been out since {sent_on}. Chase it?"
    cooldown: 3d
    key_props: [status]
    actions:
      - snooze: ["1d", "7d"]
      - dismiss: true
```

| Field | Meaning |
|-------|---------|
| `band` | **Required.** Names a declared band. |
| `query` | Candidate entities, in the search syntax (`type:`, `prop:`, …). |
| `condition` | Refines `query`'s candidates with a predicate expression — the only place date arithmetic works. See below. |
| `context` | Instead of `query`: an entity type. The candidate is the entity the page shows, on pages about an entity of that type. See [Where suggestions appear](#where-suggestions-appear). |
| `count` | Instead of `query`: fires on `"<entity_type> == 0"` — the first-run case. |
| `source` | Instead of `query`: a built-in candidate list. `flow_tasks` offers your waiting flow steps. See [`source: flow_tasks`](#waiting-flow-steps-source-flow_tasks). |
| `flows` | With `source: flow_tasks`: the flows whose steps count. Unset counts every flow. |
| `suggest` | **Required.** The message. `{property}` inserts a stored property of the candidate, and `{id}` its id. Only stored properties exist, so a computed value such as a day count cannot be inserted. An enum value reads as its label. A date reads in the property's `format:`, otherwise as `2026-11-03`, or `2026-11-03 14:05` when it has a time of day. A placeholder that names no value stays as written. |
| `actions` | The affordances offered. See below. |
| `cooldown` | How long after being *shown* to stay quiet. Defaults to 24h. On a `context` source: how long "Seen it" hides the suggestion. |
| `key_props` | Properties that make a re-triggered condition count as **new** — see below. |
| `source_world` | The world the candidate query runs in. Declared per source, never taken from the request. |
| `visible_worlds` | Worlds in which the suggestion may be displayed. Unset matches every world. Presentational only. |
| `defer_scope` | What "not now" covers: `entity` (default) or `source` — see below. |
| `visible_on` | Pages the suggestion may appear on. Unset matches every page. See [Where suggestions appear](#where-suggestions-appear). |

Exactly one of `query`, `context`, `count` or `source` must be set.

#### `condition` — dwell time and other typed comparisons

`query` selects; `condition` refines. The split exists because they are
different languages: `query` is the search syntax, pushed toward the store,
and `condition` is a predicate expression evaluated per candidate with the
same host functions triggers use.

```yaml
next_actions:
  chase-proposal:
    band: blocking
    query: "type:proposal prop:status=sent"
    condition: "entity.sent_on ~= nil and days_between(today(), entity.sent_on) >= 11"
    suggest: "{title} was sent on {sent_on} and has had no reply. Chase it?"
```

That is the shape `query` alone cannot express: "how long has this been
sitting?" needs date arithmetic, which needs the property's declared type from
the schema, which the search syntax does not consult.

**Do not put an expression in `query`.** The two syntaxes overlap without
erroring, so `query: "days_between(entity.due, today()) <= 7"` is not rejected
— it is read as a filter on a property *named*
`days_between(entity.due, today())`, matches nothing, and the source goes
quiet with no diagnostic. That is why they are separate keys rather than one
key that guesses.

Rules worth knowing:

- **`query` must name at least one entity type** when a condition is present
  (`type:task …`). A condition references `entity.<property>`, and without a
  type there is nothing to check it against.
- **The condition must be valid on *every* type the query names.** A query
  spanning `task` and `note` yields candidates of either, and the engine
  cannot know which until it holds one — so a condition valid on only one of
  them is refused at load rather than silently dropping the other's
  candidates.
- **A typo fails at startup**, not at render:
  `condition does not compile against entity type "task": unknown attribute
  "dew" on record`. A condition that silently matched nothing would be
  indistinguishable from a source with nothing to say.
- **Not available on a `count` source** — there is no entity to test.
- **`related(...)` is allowed**, as in a list condition. It is answered once
  per source, and only entities the reader may see count. See
  [Where `related(...)` works](schema.md#where-related-works).
- **Not available with free text in `query`** (`type:task urgent`). Free-text
  results are capped by relevance before the condition runs, so a condition
  matching only a hit past the cut would silently never fire. Select with
  `prop:` filters instead.

The available functions are the ones triggers use: `days_between`,
`date_add`, `rrule_next`, `today`, plus `match`, `regex`, `contains` and
`len`. See [schema.md](schema.md) for their signatures.

##### Per-user sources: `current_user`

A next action resolves for one signed-in person, so a condition may refer to
them. Three spellings, all meaning the same identity:

```yaml
next_actions:
  my-stale-tickets:
    band: attention
    query: "type:ticket prop:status=open"
    condition: "is_current_user(entity.assignee) and days_between(today(), entity.updated) > 14"
    suggest: "{title} has been yours for two weeks without movement."
  watching:
    band: ambient
    query: "type:ticket prop:status=blocked"
    condition: "has_current_user(entity.watchers)"
    suggest: "{title} — something you watch is blocked."
```

- `entity.assignee == current_user.id` — plain equality against the current
  user's id.
- `is_current_user(entity.assignee)` — the same, for a string property. Reads
  better, and is what to write when the property may be unset (an unset
  property is simply "not me", never an error).
- `has_current_user(entity.watchers)` — membership, for a **list** property:
  true when the current user is one of the values. (Lists cannot be compared
  with `==`; this is the way to ask.)
- `related(entity, 'heeft_verantwoordelijke', { id = current_user.id })` — for
  ownership held in a **relation** rather than a property: true when the walk
  reaches the current user's entity. See
  [Matching the current user](schema.md#matching-the-current-user).

`current_user.id` is the user **entity id** when your ACL policy declares a
`user_entity_type` and the signed-in principal resolves to one of its
entities, so it compares directly against a property that holds an entity id.
Without that, it is the raw principal (the header or JWT subject), and the
property must hold that string instead. `current_user.tool` (`data-entry`,
`mcp`, …) is available for diagnostics and is never a permission input.

**Fail-closed.** A per-user condition on a request that carries no identity —
a deployment without an identity source, for example — makes that source
contribute nothing for the request, with a warning in the server log naming
the source. It is never evaluated against a placeholder identity, so it can
never match "everyone's unset rows" or another user's. Other sources are
unaffected, and a condition that does not mention the current user keeps
working unauthenticated.

**Pushed to the store.** The current-user forms (and plain string equalities)
in a top-level `and` chain are lowered into the candidate query as a
pre-filter, so "tickets assigned to me" is an indexed lookup rather than a scan
of every ticket. On PostgreSQL the scalar ones (`==`, `is_current_user`) also
join the derived static-query index for that source; membership
(`has_current_user`) is pushed but not indexed. Anything under `or`/`not`, or
a typed comparison, stays Go-side — still correct, just not pre-filtered. The
full condition is always evaluated per candidate; pushdown only narrows what
is fetched.

#### `key_props` and re-triggering

A suggestion is identified by `(source, entity, key_props values)`. Without
`key_props`, a proposal going `draft → sent → draft` keeps the same identity,
so a snooze from the first draft still suppresses the second one.

Listing `key_props: [status]` makes the identity change with the status, so a
genuinely new stall surfaces even though an old snooze exists.

#### `defer_scope` — what "not now" covers

When a user snoozes or dismisses a suggestion, what were they declining?

- **`entity`** (the default) — *this item*. An ISMS task needing attention:
  they still want the other tasks, just not this one.
- **`source`** — *the interruption*. A daily quip, one entity per quip: which
  quip was on offer is incidental, and handing them another immediately is
  precisely what they said no to. Same for a "complete your profile" nudge —
  prompting about a different field a moment later is the same nag.

All three are entity-shaped sources with interpolated messages, so neither the
message template nor the query shape separates them. Only you know which a
source is, which is why it is declared rather than inferred.

A source with a `pick_one` affordance defaults to `source` scope: its
suggestion is about the set ("one of these is small"), so keying the deferral
to whichever option happened to be picked would hand back the same suggestion
with a different entity. Override it explicitly if you want per-candidate
deferral anyway.

#### `count` and the read gate

A `count` source is evaluated **through the caller's read gate** by default:
it asks "do *I* have any clients?", not "does anyone?". A principal who can
read no clients therefore sees the first-run hint.

`count_ungated: true` asks the whole-graph question instead. Use it only for a
genuinely operator-level check ("has this deployment been set up at all?") —
it discloses that entities of a type exist to someone permitted to read none
of them.

#### Waiting flow steps (`source: flow_tasks`)

A `flow_tasks` source suggests the flow steps that wait for you. Its
candidates are exactly the tasks of the **Flow tasks** page: the same read
gate and the same roles, globally or through a role relation. See
[Doing a step](flows.md#doing-a-step). It adds no rule of its own.

```yaml
next_action_bands:
  - id: todo
    label: To do
    prominence: banner

next_actions:
  signup-step:
    band: todo
    source: flow_tasks
    flows: [signup]
    suggest: "Complete {step} for {subject}"
    actions:
      - label: Open step
        navigate: "/entity/{type}/{id}?run={run}"
      - snooze: ["1d"]
```

This is the shape for a customer portal: a customer whose `signup` run
waits in its `details` state sees a banner such as "Complete Company
details for Northwind Demo B.V." on every page. The button opens the
company's page with the step form of that run in view.

- **The message.** `{flow}` is the flow's label, `{step}` the label of the
  state the run waits in, and `{subject}` the title of the subject. Any
  other `{property}` inserts a property of the subject, as on a `query`
  source. A subject you cannot read is named by its id.
- **The button.** A `navigate` offer fills `{type}` and `{id}` with the
  subject and `{run}` with the run. Without a `navigate` offer, rela adds
  an "Open" button to `/entity/<type>/<id>?run=<run>`. On the entity page,
  `?run=` scrolls the step form of that run in the Flows panel to the top of
  the page and focuses the run. The form stays there while the rest of the
  page loads, until you scroll yourself.
- **Which task.** The source offers its oldest waiting task, by start of
  the run. A snoozed or dismissed task gives way to the next oldest.
  Other sources in the same band still compete with it as usual.
- **Snooze and dismiss** hide the hint only. The task stays on the Flow
  tasks page and in the Flows panel. Each step of a run is its own
  suggestion, so when the run moves on to another waiting state, the hint
  comes back for the new step.
- **Done is gone.** A completed step leaves the task list, so the hint is
  gone on the next resolve. The page asks again after any change to a
  flow run.
- **No cooldown by default.** A waiting step is work you have to do, so
  being shown does not hide it. Set `cooldown:` to make it rest after it
  was shown.

`condition`, `key_props`, `source_world`, `pick` and `pick_one` offers do
not apply to this source and fail the load. `flows:` names are checked
when the suggestion is resolved, because `flows.yaml` reloads on its own:
a name it does not declare is logged and skipped.

### Where suggestions appear

The suggestion slot sits at the top of every page: the dashboard, lists,
boards, calendars, gantt charts, entity pages, documents, pages, forms and
search. A `statusbar` suggestion appears in the status bar instead, on the
same pages. Each page asks for its own suggestion, so what appears depends on
where the reader is.

Three keys decide where a suggestion may appear, from the widest to the
narrowest.

`next_action_surfaces` (top level) switches a kind of page on or off:

```yaml
next_action_surfaces:
  kanban: false   # no suggestions on any board
  other: true     # also on settings, analyze, history and similar pages
```

The kinds are `dashboard`, `list`, `kanban`, `calendar`, `gantt`, `entity`,
`document`, `page`, `form`, `search` and `other`. Every kind is on by default
except `other`, which covers the pages about the application rather than the
data. An unknown kind fails the load.

`suggestions` on one view overrides its kind. It is accepted on a list,
board, calendar, gantt chart, detail view, document, page, `dashboard:` and
each entry of `dashboards:`:

```yaml
lists:
  inbox:
    entity_type: task
    suggestions: false   # this list stays quiet; other lists do not
```

On an entity page, the setting of the type's detail view under `views:`
applies.

`visible_on` on a source names the pages that source may appear on. An entry
is a kind (`list`) or a kind and a view (`list:open-tasks`). For the entity
page the view is the entity type (`entity:task`):

```yaml
next_actions:
  stale-proposal:
    band: stalled
    query: "type:proposal prop:status=sent"
    suggest: "{title} is waiting for a reply."
    visible_on: [dashboard, "list:proposals"]
```

An entry that names no kind, view or entity type fails the load. So does an
empty list; omit the key to show the source everywhere. `dashboard` matches
the default dashboard and every entry of `dashboards:`. To show a source on
the default dashboard only, turn `suggestions` off on the other dashboards. The key sits on the
source, like `visible_worlds`, so placing a source means editing that source
rather than every view it should appear on.

A source switched off for a page is not queried there. A page with
suggestions switched off runs no queries at all.

#### Context sources

A `context` source is about the entity the page shows:

```yaml
next_actions:
  unblock-this:
    band: stalled
    context: task
    condition: 'entity.status == "blocked"'
    suggest: "{title} is blocked. Who can unblock it?"
```

It applies on pages about one entity of that type: the entity page, an
entity page under `pages:`, an entity document and an edit form. The type
comes from the configuration of the page, not from the browser. The entity
is read as the reader may see it, in the source's `source_world`, and
`condition` refines it like a query candidate. When the reader may not see
the entity, the answer is the same as for an entity that does not exist.

A context suggestion has no impression cooldown, because it is about the
page the reader is on: it appears on every visit. "Seen it" hides it for the
source's `cooldown`. Snooze, "not now", dismiss and mute apply as usual.

When the entity changes, the page asks again, so a suggestion the edit
settled goes away. Pages that no context source is about do not ask again
on changes.

A `visible_on` that names no page about the source's type fails the load,
because the source could never appear.

Put context sources in a band of their own, above the query sources. Within
one band, the suggestion already on screen keeps its place, so a query
suggestion carried over from the previous page would hold the slot.

#### Navigating keeps the suggestion

When the reader moves to another page, the suggestion on screen stays if it
is still allowed there and still owed. Otherwise the slot moves on. A page the
reader returns to keeps the suggestion it showed before, under the same rule. This keeps
the slot calm: without it, each click would pick a new suggestion, and the
cooldown started by the previous page would use up the queue.

### Actions

The affordances offered alongside a suggestion. Each entry sets exactly one:

```yaml
    actions:
      - navigate: "/entity/task/{id}"   # hand off to a destination
        label: "Open it"
      - action: mark-task-done          # run a configured action
      - set: { status: done }           # inline property mutation
        confirm: true
      - snooze: ["1d", "7d"]            # defer, offering these durations
      - dismiss: true                   # "not this one"
      - acknowledge: true               # "seen it" — for content sources
```

`snooze` and `dismiss` are not decoration. Without a way to say "not now", the
only way to clear a suggestion is to comply with it — which makes it a demand
rather than a hint. They are also the best signal available: a source
dismissed every time is a source to delete.

**Muting is always available**, whether or not you configure it. The UI offers
"stop suggesting this" on every suggestion, per source and per user, and it is
reversible.

A suggestion with no button to act on, no snooze and no dismiss only informs.
Its menu reads "Hide" instead of "Not now". It offers "Hide for now", which
sends `seen`, and "stop suggesting this".

### The endpoint

The SPA reads the suggestion from `GET /api/v1/_next_action` and answers it
with `POST /api/v1/_next_action`. A custom client can do the same.

The GET takes these query parameters, all optional:

| Parameter | Meaning |
|-----------|---------|
| `surface` | The kind of page: `dashboard`, `list`, `kanban`, `calendar`, `gantt`, `entity`, `document`, `page`, `form`, `search` or `other`. Without it the request counts as the default dashboard. An unknown kind is a 400. |
| `view` | The view on that page: the list, board or document name, or the entity type on an entity page. A view that does not exist gives an empty answer. |
| `entity` | The id of the entity the page shows, for context sources. A face after `@` is ignored. |
| `current_source`, `current_entity`, `current_variant` | The suggestion the reader has on screen, so it can stay. See [Navigating keeps the suggestion](#navigating-keeps-the-suggestion). |

The answer is `{"suggestion": …}`, with `null` when nothing is owed. When a
context source can apply to the page, `context_type` names its entity type.
`refresh_types` lists every type whose changes can change the answer: that
context type, and `_flow-run` when a `flow_tasks` source can apply. The SPA
asks again when an entity of one of those types changes.

The POST body names the suggestion (`source`, `entity_id`, `variant`) and a
`kind`: `snooze` (with `duration`), `dismiss`, `mute`, `unmute`, `shown` or
`seen`. `shown` starts the cooldown and does nothing for a context source.
`seen` ("Seen it") snoozes a context source for its cooldown and does nothing
for other sources.

### What is stored, and where

Snoozes, mutes and last-shown timestamps are **per user** and live in
`.rela/next-action-state.json` — never in the graph. A snooze is not a fact
about an entity; it is a fact about one person's relationship to a suggestion
at a moment, and storing it as an entity would make it visible to everyone and
audited forever.

The state is disposable: losing it costs a user a repeated suggestion, not
data.

> **Note.** With no identity source configured, every request shares one
> bucket of this state — fine for a single-user deployment, surprising for a
> shared one. Wiring any identity (JWT, header) separates it.

### A worked example

A small consultancy. Four sources, each a different shape, ordered so the
loudest is the one someone else is blocked on:

```yaml
next_action_bands:
  - id: blocking
    label: Someone is waiting
    prominence: banner
  - id: stalled
    label: In your court
    prominence: notice
  - id: tidying
    label: Spare time
    prominence: statusbar
  - id: ambient
    label: Nothing owed
    prominence: statusbar

next_actions:
  # The ball is in THEIR court. Interpolates the client so the message
  # says who you would be chasing.
  chase-proposal:
    band: blocking
    query: "type:proposal prop:status=sent"
    suggest: "The {title} proposal is out with {client}. Chase it?"
    cooldown: 3d
    key_props: [status]
    actions:
      - navigate: "/entity/{id}"
        label: "Open it"
      - snooze: ["1d", "7d"]
      - dismiss: true

  # Same shape, opposite ownership: this one is waiting on you. Quieter,
  # because nobody else is blocked.
  send-draft:
    band: stalled
    query: "type:proposal prop:status=draft"
    suggest: "{title} has been in draft a while. Send it?"
    cooldown: 3d
    key_props: [status]
    actions:
      - action: mark-sent
      - snooze: ["1d"]
      - dismiss: true

  # Nothing is wrong — there is simply an opportunity. The options come
  # from a query at render time, so they are whatever is small right now.
  spare-time:
    band: tidying
    query: "type:task prop:status=todo prop:effort=xs"
    suggest: "Got a spare moment? One of these is small."
    cooldown: 12h
    actions:
      - pick_one:
          query: "type:task prop:status=todo prop:effort=xs"
          limit: 3
          action: start-task
      - snooze: ["1d"]

  # The counterweight. A configuration made only of chores is a nag however
  # well-tuned, so the quietest band holds something that is not work.
  daily-quip:
    band: ambient
    query: "type:quip"
    suggest: "{text}"
    actions:
      - acknowledge: true
```

What this produces, as each suggestion is deferred:

1. **banner** — "The Meridian retainer proposal is out with Meridian. Chase it?"
2. **notice** — "Kessler SOW has been in draft a while. Send it?"
3. **status bar** — "Got a spare moment?", offering three small tasks
4. **status bar** — the quip
5. nothing at all

Two things worth noticing:

`chase-proposal` and `send-draft` are almost identical rules. They differ in
**band**, because who is blocked is the thing that matters — and that is a
judgement only you can make, which is why bands are operator-declared.

`spare-time` needs no `defer_scope`: a `pick_one` source defaults to `source`
scope, so declining it means "not now" for the whole idea, not just for
whichever task happened to be offered.

### Customising the look

The next-action UI emits the operator hooks documented in
[customisation.md](customisation.md): a `<rela-slot name="companion">` you can
define in `custom.js`, and `rela-na*` classes plus `data-band` /
`data-prominence` / `data-source` attributes for `custom.css`.

```js
// custom.js — a character per band
const FACES = { blocking: '🐉', stalled: '🦊', ambient: '🌙' }
customElements.define('rela-slot', class extends HTMLElement {
  static observedAttributes = ['name', 'data-band']
  connectedCallback() { this.render() }
  attributeChangedCallback() { this.render() }
  render() {
    if (this.getAttribute('name') !== 'companion') return
    this.textContent = FACES[this.getAttribute('data-band')] || '✨'
  }
})
```

## Kanbans

Kanbans provide a visual board view where entities are displayed as cards grouped into columns
(and optionally swimlanes). Cards can be dragged between columns/swimlanes to update the
underlying entity properties.

### Basic Kanban

```yaml
kanbans:
  ticket_board:
    entity_type: ticket
    title: "Ticket Board"
    column_property: status
    card:
      title: title
      fields:
        - property: priority
        - property: assignee
    edit_form: edit_ticket
    create_form: create_ticket
```

### Kanban Fields

| Field              | Type   | Description                                                |
| ------------------ | ------ | ---------------------------------------------------------- |
| `entity_type`      | string | Entity type to display on the board                        |
| `title`            | string | Board heading                                              |
| `header`           | string | Markdown rendered above the board (info/help; see below)   |
| `footer`           | string | Markdown rendered below the board                          |
| `column_property`  | string | Property to group by for columns (must be enum/custom type)|
| `columns_from`     | object | Columns from a relation's targets instead of an enum (see below) |
| `columns`          | list   | Explicit column definitions (`value`, `label`, `icon`, `collapsed`) |
| `swimlane_property`| string | Property to group by for swimlanes (optional)              |
| `swimlanes`        | list   | Explicit swimlane definitions (`value`, `label`, `icon`)   |
| `cell_colors`      | map    | A colour per cell of a swimlane board (see below)          |
| `card`             | object | Card display configuration                                 |
| `column_summary`   | list   | Aggregate lines under each column heading (see below)      |
| `edit_form`        | string | Form name for editing cards (click to open)                |
| `create_form`      | string | Form name for the "New" button                             |
| `quick_add`        | bool   | A title input under every column and cell (see below)      |
| `add_column`       | bool   | An "Add column" control at the end of the board (see below) |
| `filters`          | list   | Static filters (same as lists)                             |
| `filter_controls`  | list   | Interactive filter controls (same as lists)                |
| `query_scope`      | string | Named query scope (same as lists)                          |

#### Column and swimlane icons

Columns and swimlanes take an optional `icon:` — a **name**, not a glyph:

```yaml
columns:
  - value: open
    label: "To Do"
    icon: inbox
  - value: in-progress
    label: "In Progress"
    icon: progress
  - value: resolved
    label: "Done"
    icon: done
```

Icons are SVG and inherit the current text colour, so they follow the light /
dark theme and any styling applied to the header.

The full set is listed under [Icon names](#icon-names) below. An unknown name is
a config error at startup, which suggests the closest valid name.

A column with no `icon:` simply has no glyph, and writing `icon: none` gives the
same result — but only because a *column* derives no glyph from its type. A
sidebar item does, so for navigation the two differ: see
[Deliberately having no icon](#deliberately-having-no-icon).

You can still put an emoji directly in `label:` — it renders verbatim, and
rela will never strip or reinterpret it. But an emoji cannot take the theme's
colour and renders differently on every operating system, so `icon:` is
preferred where one of the names above fits.

#### Header and footer info regions

Boards support the same admin-authored info regions as lists — see
[Header and footer info regions](#header-and-footer-info-regions) under Lists
for the full description. `header` and `footer` accept Markdown, render as
sanitized HTML above and below the board, and are authored in
`app.yaml` only.

```yaml
kanbans:
  ticket_board:
    entity_type: ticket
    title: "Ticket Board"
    header: |
      Cards move **left to right**. Drag a card to change its status — see the
      [workflow guide](/entity/guide-ticket-workflow).
    footer: |
      _Reopening a done ticket? Talk to the maintainers first._
    column_property: status
```

The regions sit outside the board's horizontal scroll area, so they stay
visible when a wide board scrolls sideways.

Unlike lists, a kanban has **no `description` fallback** for `header`: that
alias exists on lists only because `description` predated the info regions and
was already present in configs. Set `header` directly.

### Columns

By default, columns are inferred from the enum values of `column_property` in the schema.
To customize column order or labels, define explicit columns:

```yaml
kanbans:
  ticket_board:
    entity_type: ticket
    column_property: status
    columns:
      - value: open
        label: "📥 To Do"
      - value: in-progress
        label: "🔧 In Progress"
      - value: resolved
        label: "✅ Done"
```

| Field       | Type    | Description                                         |
| ----------- | ------- | --------------------------------------------------- |
| `value`     | string  | Enum value that maps to this column                 |
| `label`     | string  | Display label (defaults to the raw enum value)      |
| `icon`      | string  | Icon name shown beside the label                    |
| `collapsed` | boolean | Start the column collapsed (see below)              |

Entities with column property values not in the explicit list are hidden from the board.

Each column heading has a coloured dot in the same colour as the value's
badge. For a custom type with a [`styles:`](#styles) entry, that is the
colour the entry gives the value. A custom type without a `styles:` entry
gets colours from rela automatically, so its columns are coloured too. A
value that has no colour, such as one left out of a `styles:` entry, keeps
the neutral grey dot.

### Columns from a relation (`columns_from`)

`columns_from` takes the columns from the targets of a relation instead of
from an enum. Each target, such as a status entity, is one column:

```yaml
kanbans:
  initiative_board:
    entity_type: task
    columns_from:
      relation: has_status
      offered_by: offers_status
      order_by: rank
      style_from: category
    card:
      title: title
    create_form: task
```

| Key          | Type   | Description |
|--------------|--------|-------------|
| `relation`   | string | Required. A relation from the card type with `max_outgoing: 1` and exactly one target type. |
| `offered_by` | string | Optional. A relation from the page's entity to the same target type. On a page tab, the columns are the targets the page's entity offers, in that relation's order. |
| `order_by`   | string | Optional. A property of the target type that orders the columns when there is no `offered_by` or no page. Ties sort by title. |
| `style_from` | string | Optional. An enum property of the target type. Each column heading takes its color from its target's value, through the app `styles:`, the same way a relation field's `style_from` colors its badge. |

`columns_from` cannot be combined with `column_property`, `columns` or
swimlanes. A card whose target is not one of the columns goes in an
**Other** column, shown only when a card needs it.

Dragging a card to another column replaces its edge with one to the new
column's target, in a single write. A card cannot be dropped on **Other**.

With a `create_form`, each column has an **Add** button. A card created from
it starts with an edge to that column's target, so it lands in the column it
was added from. On a page tab, the card is also linked to the page's entity,
as with **New**. **Add** on the **Other** column opens the form without a
target. Because every column already offers **Add**, the header **New** button
is hidden on such a board. **Create & add another** is not offered from a column, for the same
reason as from a list section.

A board whose columns come from an enum `column_property` offers **Add** in
each column too. The card starts with that column's value, and the header
**New** button is hidden. A board with swimlanes keeps **New**.

A list can group on a relation the same way: `group_by` takes `relation`,
`offered_by`, `order_by` and `style_from` with the same meaning, one section
per target.

### Collapsing columns

Every column heading has a collapse button. A collapsed column shrinks to a
narrow strip that shows its title and card count; click the strip to expand
it. On a swimlane board the column collapses across all lanes.

The browser remembers which columns a reader collapsed, per board, so the
board looks the same after a reload. This is stored locally and is not shared
between browsers or users.

`collapsed: true` on a declared column starts it collapsed, for example a
column of postponed work:

```yaml
kanbans:
  task_board:
    entity_type: task
    column_property: status
    columns:
      - value: todo
      - value: doing
      - value: postponed
        collapsed: true
```

This only sets the starting state. A reader can still expand the column, and
the board remembers that choice. Columns inferred from the enum have no config
default, so they start expanded.

You cannot drop a card onto a collapsed column. Expand it first.

### Column summaries

`column_summary` shows lines under each column heading, one per entry, such
as the number of deals and their total value in each stage of a sales
pipeline:

```yaml
kanbans:
  pipeline:
    entity_type: opportunity
    column_property: stage
    column_summary:
      - function: count
        label: Deals
      - function: sum
        property: value
        label: Totaal
    card:
      title: title
      fields:
        - property: value
          show_label: false
```

With two cards worth 3500 and 8000, the column shows "Deals: 2" and
"Totaal: € 11.500". The euro sign comes from the property, not from the
board: `value` has `display: {currency: EUR}` in `schema.yaml` (see
[Display formats](schema.md#display-formats)).

| Key        | Type   | Description |
|------------|--------|-------------|
| `function` | string | Required. `count`, `sum`, `avg` (average), `min` or `max`. |
| `property` | string | The property to aggregate. Required for every function except `count`, which counts the cards and takes no property. |
| `label`    | string | Optional. Text before the value. Defaults to "Count", "Total", "Average", "Minimum" or "Maximum". |

`sum` and `avg` need a single-valued `integer` or `decimal` property. `min`
and `max` also accept a `date` or `datetime` property, and show the earliest or latest
date. Config load checks this, and reports an unknown function, a missing
property, or a property on `count`.

A value is formatted the way the property is formatted everywhere else: a
currency property shows as money, a date as a date. Numbers use the format
of the reader's browser language. A whole number shows no decimals.

A `decimal` property is summed exactly, without the rounding errors of binary
numbers: 0.10 plus 0.20 is 0.30. A sum shows as many digits as the value with
the most. An average keeps two more digits than its values, or the property's
`scale:` when it declares one, and rounds half away from zero.

The summaries cover the cards on the board: the cards the reader may see,
after the board's filters. A card without a value adds nothing to `sum`,
`avg`, `min` or `max`. An empty column shows 0 for `count` and `sum`, and
"–" for `avg`, `min` and `max`, because those have no value. A collapsed
column shows its summaries on one line on its narrow strip.

If the property is hidden from the reader on some cards (with `visible:` in
`acl.yaml`), those values are left out. The line then ends in "(partial)",
so the reader knows the value does not cover the whole column. `count` is
never partial: it counts the cards the reader sees.

`column_summary` cannot be used on a board with swimlanes. A swimlane board
has a heading per column in every lane, so there is no single place for the
summaries. Config load reports it as an error.

The entry shape (`function`, `property`, `label`) is meant to be shared. List
footers, `group_by` headers and dashboard cards may adopt it later with the
same syntax.

### Swimlanes

Add a second grouping dimension with swimlanes. This creates a grid where columns are horizontal
and swimlanes are vertical rows:

```yaml
kanbans:
  priority_board:
    entity_type: ticket
    column_property: priority
    swimlane_property: status
    swimlanes:
      - value: open
      - value: in-progress
      - value: resolved
```

| Field   | Type   | Description                                      |
| ------- | ------ | ------------------------------------------------ |
| `value` | string | Enum value that maps to this swimlane            |
| `label` | string | Display label (defaults to the raw enum value)    |

Without explicit swimlanes, values are inferred from the schema. Entities whose swimlane
property value is not in the list are hidden.

#### Cell colours

A swimlane board is a matrix: columns by lanes. `cell_colors:` gives a cell a
background colour, so the board reads as a heat map. A DPIA risk board with
impact as columns and likelihood as lanes is an example:

```yaml
kanbans:
  risks:
    entity_type: risk
    column_property: impact
    swimlane_property: likelihood
    cell_colors:
      high:                 # a column value
        likely: error       # a lane value, then its colour
        possible:
          color: warning
          label: Medium
      low:
        rare: success
    card:
      title: title
```

- The first key is a column value and the second a lane value. Both must be a
  column or lane the board shows: a declared `columns:` or `swimlanes:` entry,
  or else a value of the property.
- A colour is a tone (`success`, `warning`, `error`, `info`, `new`) or a
  [colour name](#color-names) such as `red/700`. A tone or a bare hue such as
  `red` paints a soft tint; a shade such as `red/700` paints a strong fill.
- Each coloured cell shows a label as text, so colour is not the only cue. A
  tone shows its own name by default, in the reader's language: Good,
  Warning, Critical, Info or New in English. `label:` replaces it. Any other
  colour needs a `label:`.
- On a board with any coloured cell, every cell keeps the same padding, so
  cards line up across coloured and plain cells.
- Cards keep their own background, so they read the same in a coloured cell
  as in a plain one, in light and dark mode.
- A cell without a colour stays plain.
- `cell_colors` needs `swimlane_property` and cannot be used with
  `columns_from`. An unknown column, lane or colour, or a missing label, fails
  when the configuration loads, with a message that names the board. A cell
  with a key other than `color` and `label` fails too, with its line number.

### Card Configuration

The `card` object controls what's displayed on each card:

```yaml
card:
  title: title          # Property to use as card heading
  fields:               # Additional fields shown on the card
    - property: priority
    - property: assignee
      label: "Owner"
```

| Field    | Type   | Description                                           |
| -------- | ------ | ----------------------------------------------------- |
| `title`  | string | Property name for the card heading                    |
| `fields` | list   | Additional properties displayed as badges on the card |

Card fields use the same styling as lists — enum values are displayed with colors from `styles`.

A card field for a property with a display format, such as
`display: {currency: EUR}`, shows the value in that format, such as
"€ 3.500,00" in a Dutch browser. See
[Display formats](schema.md#display-formats).

#### Counts on cards

Two kinds of card field show a number with an icon instead of a value. They sit
in one row under the other fields:

```yaml
card:
  title: title
  fields:
    - relation: subtask-of
      direction: incoming
      display: count      # number of subtasks
      label: subtasks
    - comments: true      # number of comments
```

| Key              | Description                                                                             |
| ---------------- | --------------------------------------------------------------------------------------- |
| `display: count` | On a `relation` field: show how many related entities the reader can see.               |
| `comments: true` | Show how many comments the card's entity has. Use it without `property` or `relation`. |

A count of zero shows nothing. The label shows beside the number, for example
"2 subtasks"; it defaults to the relation's label, or "comments". With
`show_label: false` only the number and icon show, and the label stays
available to screen readers and as a tooltip.

A hidden related entity is never counted. A comment count needs commenting to
be enabled for the board's entity type, and is shown only to readers who hold
`comment:read` across the project. A reader who has it only through a role on
one entity sees no count on the card, but can still read the comments on the
entity.

`display` and `comments` are kanban-only: on a calendar or gantt field they are
a config error.

#### Busy cards

A `busy` card field shows when someone, such as an agent, works on the
card's entity now. It names a channel type from `realtime.yaml`. The card is
busy while a channel of that type on the entity has its session in a state
with status `working`:

```yaml
card:
  title: title
  fields:
    - busy: run
```

The card shows pulsing dots, the state's label and the time in that state,
such as "Planning · 3h". The time moves on each minute while the board is
open. With several busy channels it shows the one longest in its state and
"+1". A screen reader hears the type, the state and the time of each, such
as "Agent run: Planning, for 3 hours". A card that is not busy shows
nothing.

A busy field shows no label by default, because the indicator already
names the channel type to a screen reader. Set `show_label: true` to show
one before the indicator. It defaults to the channel type's name; set
`label` to change it.

| Rule | Why |
| --- | --- |
| At most one `busy` field per card | The board asks for one channel type. |
| `busy` stands alone: no `property`, `relation`, `comments` or `display` | It shows a channel, not a value. |
| The channel type exists, has a session with a `working` state and attaches to the board's entity type | Otherwise no card could be busy. |
| Kanban only | On a calendar or gantt field it is a config error. |

These rules are checked by `rela validate`, when the server starts, and when
you save in Configure. With realtime off the field loads with a warning and
shows nothing. See the busy indicator section of the realtime guide for
which states count, who sees the indicator and when it updates. A list
shows the same indicator in a [busy column](#busy-column-example).

#### Properties of related entities

A card field with both `relation` and `property` shows that property of the
related entities instead of their titles. For example, a sales pipeline of
opportunities can show the segment of the linked organisation:

```yaml
card:
  title: title
  fields:
    - relation: heeft_opportunity   # organisatie -> opportunity
      direction: incoming
      property: segment             # a property of organisatie
      show_label: false
```

| Key          | Description                                                                  |
| ------------ | ---------------------------------------------------------------------------- |
| `relation`   | The relation to follow.                                                      |
| `direction`  | `outgoing` or `incoming`. Inferred like any card relation field.             |
| `property`   | A property of the entity types at the other end of the relation.             |
| `label`      | Optional. Defaults to the property name.                                     |
| `show_label` | Optional. Default `true`.                                                    |

The value renders as the property renders elsewhere. An enum shows as a badge
in the colour from its `styles:` entry, an integer or decimal with
`display: {currency: EUR}` shows as an amount, and a date is formatted. Plain
text values are separated by commas.

A card with several related entities shows each distinct value once, in the
order of the relations. A list property adds each of its elements. A card with
no related entity, or none with a value, shows nothing for the field.

Access control applies. A related entity the reader cannot see adds nothing,
and neither does a property hidden from the reader by a `visible:` rule.

The board checks the field when the configuration loads:

- The board's entity type must be on the starting side of the relation: a
  `from` type for `outgoing`, a `to` type for `incoming`.
- `property` must exist on every entity type at the other end of the relation.
  The error names each type that lacks it.
- `display: count` cannot be combined with `property`.

This is kanban-only for now: on a calendar or gantt field it is a config error.
It reads one relation step. Sorting or filtering by a related property is not
supported.

### Quick-add

With `quick_add: true`, every column gets a title input at its foot. On a
swimlane board, every cell gets one. Type a title and press Enter: the board
creates a card in that column, and in that lane. The input clears and keeps
focus, so you can type the next card. Escape clears the input.

```yaml
kanbans:
  workshop:
    entity_type: risk
    column_property: stage
    quick_add: true
```

Quick-add is off by default. The card is made through the normal create API,
so access rules, validation and the audit log apply as for any other create.

- The new card gets the title, the column value and the swimlane value. On a
  `columns_from` board it is linked to the column's target. A card added to
  the Other column gets no link.
- The input is hidden when you may not create the type.
- A refused create shows its error under the input. The text you typed stays.
- The card gets no value for the board's `filters:` or `query_scope:`. When
  those hide the new card, a message says it was added.
- A column or lane with an empty value collects cards that have none. A card
  added there leaves the property unset.
- The type's default template applies, as with any create.

The board refuses to load when quick-add cannot make a valid card:

- the type has `id_type: manual`, since a quick-add card has no id field;
- the title property is computed, a rollup or missing;
- a required property is not the title, the column or the swimlane property,
  and has no default in the schema. Give it a default, or remove `quick_add`.

Template defaults do not count for this check. Use a schema default for a
required property.

### Adding a column from the board

With `add_column: true`, the board ends with an "Add column" control. Type a
name and press Enter. The new column is a new value of the board's
`column_property`, so this is a change to `schema.yaml`:

- the value (the name in lower case, with `_` between words) is added to the
  property's `values:`;
- the name is added under `labels:` when it differs from the value;
- when the board lists `columns:`, the column is added there too.

```yaml
kanbans:
  workshop:
    entity_type: risk
    column_property: stage   # an inline enum: type: enum, values: [...]
    add_column: true
```

The change is saved through the Configure space, the only part of rela that
writes configuration. So it needs the same things as the Configure space:

- the server runs with config editing on (`--config-editing`);
- you hold the `config:edit` permission. Without it the control is hidden.

Like any configuration save, it reloads every open page.

The control only adds to an inline enum (`type: enum` with its own
`values:`). A board whose column property uses a shared type from `types:`
refuses `add_column` at startup, because a new value there would reach every
property that uses the type. Change a shared type in the Configure space. A
`columns_from` board or a wall adds columns as groups instead.

When the board lists `columns:`, it can leave out values the property has.
Typing the name of such a value adds it to the board. The schema does not
change.

Some schemas cannot be edited this way:

- A type from a namespace is declared in another file. The board refuses
  `add_column` at startup.
- The Configure space does not edit a `schema.yaml` that uses `includes:`,
  and a property inherited through `extends:` is not on the type's own
  entry. In both cases the control shows the reason when you press Enter.

### Drag and Drop

Cards can be dragged between columns (and swimlanes if configured). Dropping a card updates
the entity's column property (and swimlane property) and saves the change to disk. The board
re-renders to reflect the new state.

### Navigation

Add kanban boards to the sidebar using the `kanban` field in navigation entries:

```yaml
navigation:
  - group: "Boards"
    items:
      - label: "Ticket Board"
        kanban: ticket_board
      - label: "Priority Board"
        kanban: priority_board
```

### Keyboard Shortcuts

| Key | Action                              |
| --- | ----------------------------------- |
| `N` | Open the create form (if configured)|

### Complete Example

```yaml
kanbans:
  ticket_board:
    entity_type: ticket
    title: "Ticket Board"
    column_property: status
    columns:
      - value: open
        label: "📥 To Do"
      - value: in-progress
        label: "🔧 In Progress"
      - value: resolved
        label: "✅ Done"
    card:
      title: title
      fields:
        - property: priority
        - property: assignee
    edit_form: edit_ticket
    create_form: create_ticket
    filter_controls:
      - property: priority
        widget: select

  priority_board:
    entity_type: ticket
    title: "Priority Board"
    column_property: priority
    swimlane_property: status
    swimlanes:
      - value: open
      - value: in-progress
      - value: resolved
    card:
      title: title
      fields:
        - property: assignee
    edit_form: edit_ticket
    create_form: create_ticket
    filters:
      - property: status
        operator: "!="
        value: closed
```

## Navigation

The navigation section defines the sidebar menu. Each entry is either a direct item (linking to a
list, kanban, dashboard, search or settings page) or a **group** containing multiple items:

```yaml
navigation:
  - label: "Dashboard"
    dashboard: true
  - group: "Tickets"
    items:
      - label: "Open Tickets"
        list: open_tickets
      - label: "All Tickets"
        list: all_tickets
  - group: "Reference Data"
    collapsed: true
    items:
      - label: "Categories"
        list: categories
  - label: "Search"
    search: true
```

### Direct Items

| Field       | Type   | Description                                                    |
| ----------- | ------ | -------------------------------------------------------------- |
| `label`     | string | Menu item text                                                 |
| `list`      | string | List name to navigate to (mutually exclusive with other types) |
| `kanban`    | string | Kanban board name to navigate to                               |
| `dashboard` | bool or string | `true` links the default dashboard; a name links a [named dashboard](#named-dashboards-dashboards) |
| `graph`     | bool   | Link to the graph explorer                                     |
| `document`  | string | Standalone document to open (see [Standalone documents](#standalone-documents)) |
| `page`      | string | Page to open, with its views as tabs (see [Pages](#pages)) |
| `search`    | bool   | Link to the search page; the pinned Search row is then left out |
| `settings`  | bool   | Link to the settings page                                      |
| `grid`      | string | Record grid to open (see [Grids](#grids)) |
| `analysis`  | bool   | Link to the Analysis page; the pinned Analysis row is then left out (see [Built-in sidebar rows](#built-in-sidebar-rows-builtins)) |
| `action`    | string | Action ID to trigger when clicked (renders as a sidebar button)|
| `pile`      | string | Name of the user's own pile to open in the flyout (see [A pile in the sidebar](#a-pile-in-the-sidebar)) |
| `entities`  | string | Entity type whose entities are listed as links; only inside a group (see [Entity lists in a group](#entity-lists-in-a-group)) |
| `icon`      | string | Icon name; overrides the icon derived from the entry type (see below) |
| `permission`| string | Hide this entry from users who lack the named ACL permission (see below) |
| `open`      | string | `page` (default) navigates; `flyout` slides the list out of the sidebar (see below) |
| `weight`    | string | `main` keeps the entry in reach on a phone, as a tab (see below) |
| `status`    | list   | Up to three rules that mark the entry with a count (see below) |

#### A pile in the sidebar

`pile:` puts one of the user's own [piles](#piles) in the navigation, for
example a Notifications pile that triggers fill:

```yaml
navigation:
  - label: 'Notifications'
    icon: bell
    pile: Notifications
```

- The row opens the pile in the flyout and shows its item count.
- Each user gets their own pile of that name. It is created the first time the
  user opens the row, if no trigger has made it already. Names ignore case.
- The pile is no longer listed in the Piles group, so it does not appear twice.
- Without `label`, the row shows the pile name. Without `icon`, it shows the
  `layers` glyph.
- `pile:` may also name the key of a [declared pile](#declared-piles), such as
  `pile: inbox`. The key is matched before any name. On a pile with read
  state, the row counts unread items rather than all items.

#### Opening a list as a flyout

`open: flyout` shows a list in a panel that slides out of the sidebar over the
current page, for a quick look without leaving it:

```yaml
navigation:
  - label: "My Tickets"
    list: my_tickets
    open: flyout
```

The panel lists the rows by title. Clicking a row opens its detail in a second
panel beside the first. The panels close on Escape, on their close button, on
a second click on the sidebar entry, and whenever you navigate to another
page. The entry is still a link to the list's page, so a Cmd-click or a middle
click opens the full list in a new tab.

A detail panel, here or beside a list, has no action buttons in its header.
Its "⋯" menu offers what the entity's full page offers the same user: its
commands and copies, Edit, its other faces, History, the export formats,
Duplicate and Delete.

A named dashboard also accepts `open: flyout`. Deck shows the dashboard
and a tab for the reader’s piles in the same panel. For example:

```yaml
navigation:
  - label: My tasks
    dashboard: my_tasks
    open: flyout
builtins:
  piles: {hidden: true}
  nav_filter: {hidden: true}
  theme: {hidden: true}
```

These optional settings hide the automatic pile groups, the navigation
filter and the theme switch in the sidebar. Explicit pile links stay in
place. The reader can still change the theme in Settings.

A list with [`group_by`](#grouping-group_by) shows its rows under section
headings in the flyout too. Only sections with rows are shown. The flyout
still loads only the first 50 rows and says how many it left out. In a
[date-bucketed](#date-buckets) list, each row shows when it is due within its
bucket: the time under **Today**, the weekday under **Tomorrow** and **Next 7
days**, and a short date otherwise.

#### Main entries

`weight: main` marks a destination the user needs in reach at all times. A
phone shows each main entry as a tab beside Home, Menu and Search, in menu
order:

```yaml
navigation:
  - label: "Contacts"
    list: contacts
    weight: main
```

- At most three entries in one navigation tree (the top-level one, or one
  space's) may be main, and no two may open the same destination.
- Only an entry that opens a page can be main: a list, kanban, calendar,
  gantt, sankey, grid, document, page, dashboard, search, settings, analysis
  or pile entry. A group, an action, an `entities:` entry and an
  `open: flyout` entry cannot, nor a list that another entry opens as a
  flyout. A space's `home:` takes no `weight:`: it is the Home tab already.
- Entries inside a group may be main. A wide screen ignores `weight:`.

#### Status indicators

`status:` marks a list entry with a count of its rows, so a user can see where
work waits without opening the list:

```yaml
navigation:
  - label: "My Tasks"
    list: my_tasks
    status:
      - tone: error
        label: "{count} overdue"
        condition: "days_between(entity.due, today()) < 0"
      - tone: new
        label: "{count} open"
```

Each rule has three keys:

| Key         | Required | Description |
|-------------|----------|-------------|
| `tone`      | yes      | `new`, `info`, `warning`, `error` or `success` |
| `label`     | yes      | The marker text. `{count}` is replaced by the count; no other value is interpolated |
| `condition` | no       | A predicate expression, as in a list `condition:`. Without one, the rule counts every row |

The rules are tried in order and the first with a count above zero is shown.
When every rule counts zero, the entry has no marker. An entry takes at most
three rules.

The count is taken over exactly the rows the list itself shows the user: the
same read access, query scope, static `filters:` and list `condition:`. A rule
condition may name `current_user`, so `is_current_user(entity.assignee)` counts
the user's own rows.

Only `list:` entries accept `status:`. An unknown tone, a missing label, more
than three rules or a condition that does not compile is a config error, which
names the entry and the rule.

The counts are served per user by `GET /api/v1/_nav_status`, apart from the
sidebar:

```json
{"items": {"2.1": {"tone": "error", "label": "3 overdue", "count": 3}}}
```

The key is the entry's position in the navigation tree, counted from zero: `2`
for the third top-level entry, `2.1` for the second item of that group. The
sidebar response carries it on each entry that has rules, as `status_key`. An
entry hidden by `permission:` gets no count.

#### Item icons

Each entry gets an icon from its *type* — every `list:` entry the same list
glyph, every `kanban:` the same board glyph. In a sidebar with several lists
that means several identical rows, distinguishable only by their labels.

`icon:` overrides it:

```yaml
navigation:
  - group: "Tickets"
    items:
      - label: "My Tickets"
        list: my_tickets
        icon: inbox
      - label: "Open Tickets"
        list: open_tickets
        icon: status
      - label: "All Tickets"
        list: all_tickets # no icon: keeps the derived list glyph
```

Valid names are the same set kanban columns use — see
[Icon names](#icon-names). An unknown name is a config error at startup, which
suggests the closest valid name.

An `action:` entry derives no icon of its own, so `icon:` is the only way to
give one a symbol. A **group** cannot take an icon — it renders as a plain
section title with nowhere to put one — and naming one there is an error
rather than silently ignored.

##### Deliberately having no icon

Every entry gets a glyph from its *type*, so a sidebar of five lists shows five
identical list icons. That is not always what you want: Apple's interface
guidelines advise using menu icons
[sparingly and with purpose](https://developer.apple.com/design/human-interface-guidelines/menus#Icons),
and a menu where every row carries a glyph signals no more than one where none
do. Reserving icons for the entries that deserve emphasis is a real design
choice, and `icon: none` is how you express it:

```yaml
navigation:
  - group: "Tickets"
    items:
      - label: "My Tickets"
        list: my_tickets
        icon: inbox # the one entry worth calling out
      - label: "Open Tickets"
        list: open_tickets
        icon: none
      - label: "All Tickets"
        list: all_tickets
        icon: none
```

A `none` entry keeps its place in the icon column, so its label stays aligned
with the labelled siblings above it rather than jumping left.

Note the difference from leaving `icon:` off altogether: an absent `icon:` means
*"use the glyph for this entry's type"*, whereas `none` means *"draw nothing"*.

The one exception is the **collapsed** sidebar, which hides every label. A row
with neither icon nor label would be invisible but still clickable, so a `none`
entry shows its type glyph again while collapsed — there is nothing left for it
to be distinguished from.

### Icon names

Icon names are used by `icon:` on navigation items and on kanban columns and
swimlanes. They are names, not glyphs: rela renders each as an inline SVG that
inherits the surrounding text colour, so icons follow the light / dark theme
instead of fighting it the way an emoji does.

<!-- BEGIN generated: icons -->
The 219 names below are the complete set. This table is **generated** from the
same definition the server validates against and the app renders from, so it
cannot fall out of step with either — an earlier hand-written copy went stale
within a single release, which is why it is machine-written now.

Use `none` to suppress an icon entirely; it is not in the table because it
draws nothing.

#### Navigation

| Name | Glyph | Description |
| --- | --- | --- |
| `dashboard` | House | Home or landing view |
| `list` | List | List view; the default list glyph |
| `kanban` | Kanban | Board view; the default kanban glyph |
| `calendar` | CalendarDays | Calendar view |
| `gantt` | ChartGantt | Gantt view |
| `sankey` | Waypoints | Sankey flow diagram |
| `search` | Search | Search |
| `settings` | Settings | Settings or configuration |
| `apps` | Blocks | Custom apps section |
| `document` | FileText | Document view; also the fallback glyph |
| `table` | Table2 | Tabular data |
| `grid` | LayoutGrid | Grid or tile layout |
| `layout` | LayoutDashboard | Dashboard or panel layout |
| `rows` | Rows3 | Row-oriented layout |
| `columns` | Columns3 | Column-oriented layout |
| `menu` | Menu | Menu or hamburger |
| `panel` | PanelLeft | Side panel |
| `filter` | Funnel | Filter or narrow a result set |
| `sliders` | SlidersHorizontal | Adjustable settings or controls |
| `expand` | Maximize2 | Expand or maximize |
| `collapse` | Minimize2 | Collapse or minimize |

#### Status & workflow

| Name | Glyph | Description |
| --- | --- | --- |
| `inbox` | Inbox | Incoming or unstarted work |
| `status` | CircleDot | Generic status; a dot in a circle |
| `done` | CircleCheck | Completed or resolved |
| `check` | Check | A bare check mark |
| `cancelled` | CircleX | Cancelled or rejected |
| `blocked` | Ban | Blocked or forbidden |
| `paused` | CirclePause | Paused or on hold |
| `active` | CirclePlay | Started; a play triangle in a circle |
| `progress` | LoaderCircle | Work underway; a partial ring |
| `skipped` | CircleSlash | Skipped or not applicable |
| `pending` | CircleEllipsis | Awaiting input; an ellipsis in a circle |
| `warning` | TriangleAlert | Warning or caution; a TRIANGLE |
| `alert` | CircleAlert | Alert or error; a CIRCLE |
| `info` | Info | Informational note |
| `help` | CircleQuestionMark | Help or unanswered question |
| `flag` | Flag | Flagged for attention |
| `star` | Star | Favorite or highlight |
| `bookmark` | Bookmark | Saved for later |
| `pin` | Pin | Pinned to the top |
| `flame` | Flame | Hot or high priority |
| `loading` | Loader | In-flight or loading |
| `workflow` | Workflow | A process or pipeline |
| `milestone` | Milestone | A milestone or checkpoint |
| `target` | Target | A goal or target |

#### Time

| Name | Glyph | Description |
| --- | --- | --- |
| `clock` | Clock | A point in time |
| `timer` | Timer | Elapsed or remaining time |
| `hourglass` | Hourglass | Waiting or long-running |
| `history` | History | Past revisions or an audit trail |
| `schedule` | CalendarClock | A scheduled or recurring event |
| `calendar-check` | CalendarCheck | A confirmed or completed date |
| `alarm` | AlarmClock | A reminder or alarm |
| `sunrise` | Sunrise | Start of day |
| `sunset` | Sunset | End of day |

#### People & orgs

| Name | Glyph | Description |
| --- | --- | --- |
| `user` | User | A single person |
| `users` | Users | A team or group |
| `user-add` | UserPlus | Add or invite a person |
| `user-check` | UserCheck | An approved or verified person |
| `user-remove` | UserX | Remove or deactivate a person |
| `contact` | Contact | A contact record |
| `organization` | Building2 | A company or organization |
| `briefcase` | Briefcase | Work or a business matter |
| `handshake` | Handshake | An agreement or partnership |
| `award` | Award | A recognition or certification |
| `trophy` | Trophy | An achievement |
| `graduation` | GraduationCap | Training or education |

#### Communication

| Name | Glyph | Description |
| --- | --- | --- |
| `mail` | Mail | Email |
| `mail-open` | MailOpen | Read email |
| `message` | MessageSquare | A comment or single message |
| `discussion` | MessagesSquare | A thread or discussion |
| `send` | Send | Send or submit |
| `phone` | Phone | A phone call |
| `video` | Video | A video call or recording |
| `bell` | Bell | Notifications |
| `bell-active` | BellRing | An active or unread notification |
| `announce` | Megaphone | An announcement or broadcast |
| `feed` | Rss | A feed or subscription |

#### Files & storage

| Name | Glyph | Description |
| --- | --- | --- |
| `file` | File | A generic file |
| `files` | Files | Several files |
| `file-add` | FilePlus | Create a file |
| `file-check` | FileCheck | An approved or validated file |
| `file-code` | FileCode | A source or config file |
| `spreadsheet` | FileSpreadsheet | A spreadsheet or tabular export |
| `folder` | Folder | A folder |
| `folder-open` | FolderOpen | An open folder |
| `hierarchy` | FolderTree | A hierarchy or nested structure |
| `archive` | Archive | Archived or inactive items |
| `package` | Package | A package or release |
| `box` | Box | A container or unit |
| `boxes` | Boxes | Inventory or a collection |
| `database` | Database | A database |
| `server` | Server | A server or host |
| `disk` | HardDrive | Storage or a disk |
| `cloud` | Cloud | A cloud service |
| `upload` | Upload | Upload |
| `download` | Download | Download |
| `attachment` | Paperclip | An attachment |
| `printer` | Printer | Print |

#### Actions

| Name | Glyph | Description |
| --- | --- | --- |
| `add` | Plus | Create or add |
| `remove` | Minus | Remove or subtract |
| `close` | X | Close or dismiss |
| `edit` | Pencil | Edit |
| `write` | PenLine | Compose or annotate |
| `erase` | Eraser | Clear or erase |
| `delete` | Trash2 | Delete |
| `copy` | Copy | Copy |
| `clipboard` | Clipboard | Paste or clipboard |
| `checklist` | ClipboardList | A checklist or task list |
| `approve` | ClipboardCheck | Approve or sign off |
| `save` | Save | Save |
| `refresh` | RefreshCw | Refresh or re-run |
| `undo` | RotateCcw | Undo or revert |
| `play` | Play | Run or start |
| `pause` | Pause | Pause |
| `stop` | Square | Stop |
| `skip` | SkipForward | Skip ahead |
| `share` | Share2 | Share |
| `link` | Link | A link or relation |
| `external` | ExternalLink | An external link |
| `cut` | Scissors | Cut or split |

#### Security

| Name | Glyph | Description |
| --- | --- | --- |
| `lock` | Lock | Locked or private |
| `unlock` | LockOpen | Unlocked or public |
| `key` | KeyRound | A key or credential |
| `shield` | Shield | Protection or a control |
| `shield-check` | ShieldCheck | A verified or passing control |
| `shield-alert` | ShieldAlert | A failing or at-risk control |
| `visible` | Eye | Visible or watched |
| `hidden` | EyeOff | Hidden or redacted |
| `fingerprint` | FingerprintPattern | Identity or authentication |

#### Analysis

| Name | Glyph | Description |
| --- | --- | --- |
| `chart-bar` | ChartColumn | A bar chart |
| `chart-line` | ChartLine | A line chart or trend |
| `chart-pie` | ChartPie | A pie chart or breakdown |
| `trending-up` | TrendingUp | An increasing metric |
| `trending-down` | TrendingDown | A decreasing metric |
| `activity` | Activity | Activity or a live signal |
| `gauge` | Gauge | A measure against a threshold |
| `calculator` | Calculator | A calculation |
| `percent` | Percent | A proportion |
| `scale` | Scale | A balance or trade-off |
| `layers` | Layers | Layers or grouping |

#### Development

| Name | Glyph | Description |
| --- | --- | --- |
| `code` | Code | Source code |
| `terminal` | Terminal | A command or shell |
| `bug` | Bug | A defect |
| `branch` | GitBranch | A branch |
| `commit` | GitCommitHorizontal | A commit |
| `merge` | GitMerge | A merge |
| `pull-request` | GitPullRequest | A pull request |
| `component` | Component | A component or module |
| `puzzle` | Puzzle | A plugin or extension |
| `cpu` | Cpu | Compute or hardware |
| `network` | Network | A network or topology |
| `wrench` | Wrench | A tool or maintenance task |
| `hammer` | Hammer | Building or construction |
| `cog` | Cog | A mechanism or job |
| `flask` | FlaskConical | A conical flask; an experiment or trial |
| `beaker` | Beaker | A wide-mouthed beaker; research or measurement |
| `microscope` | Microscope | Close inspection |

#### Knowledge

| Name | Glyph | Description |
| --- | --- | --- |
| `book` | Book | A book or manual |
| `book-open` | BookOpen | A guide or open reference |
| `library` | Library | A collection of documents |
| `news` | Newspaper | News or an article |
| `scroll` | Scroll | A policy or long document |
| `note` | StickyNote | A short note |
| `notebook` | NotebookPen | A notebook or journal |
| `idea` | Lightbulb | An idea or proposal |
| `tag` | Tag | A single tag or label |
| `tags` | Tags | Several tags |
| `hash` | Hash | An identifier or channel |

#### Places & logistics

| Name | Glyph | Description |
| --- | --- | --- |
| `location` | MapPin | A place |
| `map` | Map | A map or overview |
| `globe` | Globe | Global or international |
| `compass` | Compass | Orientation or discovery |
| `route` | Route | A route or path |
| `truck` | Truck | Delivery or shipping |
| `plane` | Plane | Air travel |
| `car` | Car | Road travel |
| `train` | TramFront | Rail travel |
| `ship` | Ship | Sea freight or travel |
| `bed` | Bed | Accommodation |

#### Commerce

| Name | Glyph | Description |
| --- | --- | --- |
| `cart` | ShoppingCart | An order or basket |
| `card` | CreditCard | A payment method |
| `money` | Banknote | Cash or an amount |
| `invoice` | Receipt | An invoice or receipt |
| `wallet` | Wallet | A budget or account |
| `price` | CircleDollarSign | A price or cost |
| `gavel` | Gavel | A legal or judicial matter |

#### Devices & media

| Name | Glyph | Description |
| --- | --- | --- |
| `monitor` | Monitor | A desktop or display |
| `laptop` | Laptop | A laptop |
| `phone-device` | Smartphone | A mobile device |
| `tablet` | Tablet | A tablet |
| `image` | Image | An image |
| `camera` | Camera | A photo or capture |
| `mic` | Mic | Audio input |
| `music` | Music | Audio or music |
| `headphones` | Headphones | Listening or playback |
| `wifi` | Wifi | Connectivity |
| `battery` | Battery | Power level |
| `power` | Power | On or off |
| `plug` | Plug | An integration or connection |

#### Health & environment

| Name | Glyph | Description |
| --- | --- | --- |
| `heart` | Heart | A favorite or wellbeing |
| `pulse` | HeartPulse | Health or a live check |
| `stethoscope` | Stethoscope | A medical or diagnostic matter |
| `leaf` | Leaf | Sustainability |
| `tree` | TreePine | Nature or long-term growth |
| `sprout` | Sprout | Something new or growing |
| `recycle` | Recycle | Reuse or a cycle |
| `droplet` | Droplet | Liquid or a measurement |
| `temperature` | Thermometer | Temperature or intensity |
| `rain` | CloudRain | Rain or poor conditions |
| `snow` | Snowflake | Cold or frozen |
| `wind` | Wind | Wind or airflow |

#### Theme

| Name | Glyph | Description |
| --- | --- | --- |
| `sun` | Sun | Light mode |
| `moon` | Moon | Dark mode |
| `palette` | Palette | Colors or theming |
| `brush` | Brush | Styling or appearance |
| `contrast` | Contrast | Contrast or a display setting |
| `sparkles` | Sparkles | Something new, generated, or featured |
| `zap` | Zap | Fast or automated |
| `rocket` | Rocket | A launch or release |
<!-- END generated: icons -->

### Groups

| Field       | Type   | Description                                              |
| ----------- | ------ | -------------------------------------------------------- |
| `group`     | string | Group header text (displayed as uppercase label)         |
| `collapsed` | bool   | Default collapsed state (accepted and sent on the wire; the current SPA renders groups always expanded) |
| `items`     | list   | List of direct navigation items within the group         |
| `items_from`| map    | Fill the group with the rows of a list (see [Generated items](#generated-items-items_from)) |

Groups appear as titled sections in the sidebar. The `collapsed` flag is kept in the config
schema and the sidebar API response for compatibility, but the current SPA does not render a
collapse toggle — groups are always expanded. (The old server-rendered UI persisted collapse
state in `.rela/ui-state.json`; that mechanism has been removed.)

Nested groups are not supported. If an item inside `items` has a `group` field, config validation
will reject it with a clear error message.

The first navigable entry is the default landing page — the first direct item, or the first item
inside the first group. Order matters; items appear in the sidebar in the order listed.

### Entity lists in a group

An `entities:` item lists entities as sidebar links, one link per entity. Use it
for things people open often, such as the projects that are currently active:

```yaml
navigation:
  - group: "Active projects"
    items:
      - entities: project
        query_scope: active
        sort:
          - property: title
```

| Field         | Type   | Description |
| ------------- | ------ | ----------- |
| `entities`    | string | The entity type to list. |
| `query_scope` | string | A [query scope](#query-scopes) declared on that type. Optional. |
| `sort`        | list   | Link order, in the same form as a list's `sort:`. Optional. |
| `icon`        | string | Icon drawn before every link. Optional. |
| `permission`  | string | Hides the item, as for any other entry. Optional. |

The rules:

- **It must sit inside a group.** The group title is the heading for the links.
  An `entities:` item at the top level is a config error.
- **It takes no `label:`.** Each link shows its entity's display name (see
  [Display names](#display-names)).
- **It has exactly one kind.** Combining `entities:` with `list:`, `kanban:` or
  another destination is a config error. `query_scope:` and `sort:` are only
  valid next to `entities:`.
- **Scopes work as they do for a list.** With no `query_scope:`, the type's
  `default` scope applies; `query_scope: all` withdraws it. A scope the type does
  not declare is a config error.
- **Order.** Without `sort:`, the type's `default_sort` applies, and without that
  the links are in id order.
- **Up to 100 links are shown.** If a set is often larger, point a `list:`
  entry at it instead.
- **A group left without links is hidden.** This happens when no entity
  matches, while the links load, and when they fail to load. The group
  reappears when an entity starts to match.

The links are **per user**. The sidebar only carries the definition. The
browser then asks the ordinary list API for the rows, so each user sees only
the entities they may read, in the current world, and a scope that reads
`current_user` gives each person their own set. The links update when an
entity of that type changes, without a page reload.

One limit: if a user loses access to an entity, a link they already have on
screen stays until the next update of that entity type or a page reload.
Following the link then shows the ordinary "not found" page.

### Generated items (`items_from`)

`items_from:` fills a group with entities instead of fixed entries. Each row of
a list becomes one sidebar entry, labelled with the row's title:

```yaml
navigation:
  - group: "Topics"
    items_from:
      list: actieve_topics
      page: topic
      limit: 20
      initial: { relation: is_topic_eigenaar_van, direction: incoming }
      create: true
```

| Field       | Description |
| ----------- | ----------- |
| `list`      | The list whose rows become entries. Required. The entries are the list's own rows, in the list's order: its filters, `condition:`, sort and query scope all apply. |
| `page`      | An [entity page](#entity-pages) for the list's entity type. An entry opens that page for its entity. Without `page`, an entry opens the entity's detail view. |
| `limit`     | The most entries to show, from 1 to 50. The default is 20. |
| `initial`   | A letter badge in front of each entry. Set `property` for the first letter of one of the row's properties, or `relation` for the first letter of a related entity's title, such as the owner. `direction` picks the side of the relation, and is needed only when the relation connects the type to itself. |
| `create`    | Show a "+" on the group heading that creates a row of the list. It opens the list's `create_form:`, or else the type's create form, and then the new entity's page. In a space with [`after_create: stay`](#spaces) the current page stays instead. It is shown only to a user who may create the type. A group that offers it stays in the sidebar when it has no entries, so the first one can be made. In a read-only workspace there is no "+", so an empty group is left out. |
| `status`    | A count of related rows on each entry. See [Counts and children](#counts-and-children). |
| `children`  | Related rows one level under each entry. See [Counts and children](#counts-and-children). |

A group with `items_from` cannot also have `items`, and cannot have a group-level
`status:`. Use `items_from.status` for a count on each entry.
`items_from` is only allowed on a group.

#### Counts and children

An entry can show a count, and can have entries of its own one level down:

```yaml
navigation:
  - group: Areas
    items_from:
      list: areas
      page: area
      status: { list: open_todos, via: in_area, tone: info, label: "{count}" }
      children:
        list: active_projects
        via: in_area
        page: project
        limit: 10
        status: { list: open_todos, via: in_project, tone: info, label: "{count}" }
```

`children` has these fields:

| Field       | Description |
| ----------- | ----------- |
| `list`      | The list whose rows become child entries, in the list's order. Required. |
| `via`       | The relation between a child row and its parent row. Required. |
| `direction` | The side of `via`, seen from the child row. Needed only when the relation connects a type to itself. |
| `page`      | An entity page for the child list's type. Without it, a child opens the entity's detail view. |
| `limit`     | The most children per entry, from 1 to 50. The default is 20. An entry with more ends with a **Show all** child that opens the entry. |
| `status`    | A count on each child entry. |

There is one child level: `children` has no `children`, `initial` or
`create`.

`status` has these fields:

| Field       | Description |
| ----------- | ----------- |
| `list`      | The list whose rows are counted. Required. Its filters, `condition:` and scope decide which rows count. |
| `via`       | The relation between a counted row and the entry. Required. |
| `direction` | The side of `via`, seen from the counted row, as for `children`. |
| `tone`      | `new`, `info`, `warning`, `error` or `success`, as for [status indicators](#status-indicators). |
| `label`     | The marker's text. `{count}` is the only variable. |

A count of zero shows nothing. Children and counts follow the same access
rules as the entries: only rows the user may read are shown or counted. A
child's count covers only the children the entry shows.

The server reads the children and counts in a fixed number of queries per
group, whatever the number of entries. The rows it reads grow with the number
of related rows.

The entries follow the same access rules as the list. A user sees only the rows
the list shows them, and a title they may not read shows as the entity id. An
initial from a related entity appears only when the user may read that entity
and its title. When a row has several related entities, the one with the lowest
id gives the initial.

When the list has more rows than `limit`, the group ends with a **Show all**
entry that opens the list. A group with no rows for this user is not shown. An
entry is highlighted while its page is open, on any tab.

The entries are not in the sidebar response. The SPA fetches them from
`GET /api/v1/_nav_items`, which answers per user:

```json
{
  "items": {
    "1": {
      "entries": [
        { "id": "TOPIC-1", "type": "topic", "label": "Gezondheid", "initial": "J",
          "status": { "tone": "info", "label": "3", "count": 3 },
          "children": [{ "id": "PRJ-1", "type": "project", "label": "Launch" }],
          "children_truncated": false }
      ],
      "truncated": true
    }
  }
}
```

The key is the group's `items_key` from the sidebar response. It is positional,
like a [status key](#status-indicators). With spaces, pass `?space=<id>` the
same way as for status. The SPA refetches the entries when the user navigates
and shortly after an entity changes. Linking or unlinking an owner sends no
live update, so a changed initial shows on the next navigation.

### Hiding entries a user cannot act on (`permission:`)

An entry with a `permission:` is omitted from the sidebar for principals who do
not hold that permission — a global named permission granted through a role's
`permissions:` list in `acl.yaml`, the same mechanism behind `history:read` and
the `delegate-*` family:

```yaml
navigation:
  - label: "Tickets"
    list: all_tickets
  - label: "Audit log"
    list: audit_log
    permission: admin:read      # only holders see this entry
  - group: "Admin"
    items:
      - label: "Settings"
        settings: true
        permission: admin:settings
```

A group whose every item is hidden disappears with them, so you never get a
heading with nothing under it. `permission:` is not valid **on** a group —
gate the items instead.

A principal holds the permission when one of its roles grants it. That role
may be global (an assignment, a group, an asserted claim). It may also come
from a `role_relations:` edge on any entity. So a role that applies to some
records can also show the menu entries for those records. In this example a
customer holds the `customer` role on its own account through `customer-of`,
and that role's `portal.use` permission shows the "My account" entry:

```yaml
# acl.yaml
roles:
  staff:
    permissions: [customers.manage]
  customer:
    read: [account, invoice]
    permissions: [portal.use]
role_relations:
  customer-of:
    confers: customer
    requires_permission: customers.manage

# app.yaml
navigation:
  - label: "My account"
    list: my_accounts
    permission: portal.use
```

The principal, or a group it belongs to, must hold at least one such edge
whose `when:` holds. This rule applies to the `permission:` of navigation
entries, page tabs, spaces and dashboard cards. Gates that allow an action
(commands, actions, documents and the built-in permissions such as
`history:read`) count global roles only.

Behaviour without a policy: with no `acl.yaml`, every entry is shown — nothing
is denied when nothing is configured. The same applies under `--read-only`,
which restricts *writes* and leaves reads untouched, so there is no permission
model to consult and no reason to hide read surfaces from an observe-only
operator.

**This is a convenience, not a security control.** It keeps menu entries a user
cannot act on out of their way; it does not protect anything. The target of a
hidden entry behaves exactly as it always did — type its URL and you reach it,
and a list still returns its ACL-scoped rows, which for someone permitted to
read none of them is simply an empty list. Nor is anything concealed:
`/api/v1/_config` serves the whole navigation tree to every principal.

So do not use `permission:` here *instead of* real access control. What
protects your data is the read ACL on the entities themselves; this only
decides what appears in a menu.

One caveat worth knowing: the permission name is **not** checked against
`acl.yaml` at config load (the same is true of `commands:` and `documents:`).
A typo like `admin:raed` produces an entry nobody can see, with no error. If a
menu item has vanished, check the spelling against the `permissions:` list on
your roles first.

Direct items and groups can be freely mixed in any order.

### Built-in sidebar rows (`builtins:`)

Above the navigation, the sidebar pins rows that rela adds itself: Search,
Inbox, Flow tasks, Flow runs and Analysis. Inbox appears only when the project
has channels, and the two flow rows only when it has flows. By default every
row is shown.

The sidebar header also holds a date picker, "Now" until a date is picked, that
shows the data as it was on that date. It appears only when the storage keeps
version history (the database backends). `builtins:` hides it in the same way,
under the name `as_of`.

`builtins:` hides a row, or shows it only to users who hold a permission:

```yaml
builtins:
  search: { hidden: true }              # hidden for everyone
  analysis: { permission: admin:read }  # only holders see it
```

| Row name     | Row        |
| ------------ | ---------- |
| `search`     | Search     |
| `inbox`      | Inbox      |
| `flow_tasks` | Flow tasks |
| `flow_runs`  | Flow runs  |
| `analysis`   | Analysis   |
| `as_of`      | The date picker in the sidebar header |
| `shortcuts`  | The Shortcuts button in the sidebar footer, which opens the keyboard shortcuts help |
| `settings`   | The Settings button in the sidebar footer |
| `about`      | The About button in the sidebar footer, which shows only when [the About dialog](#the-about-dialog) has something to show |

An entry sets `hidden: true`, or `permission:`, `hidden_on_phone: true` or
both. An unknown row name, an entry with none of them, `hidden` together with
`permission` or `hidden_on_phone`, and a top-level `builtins:` next to
`spaces:` all fail to load. With [spaces](#spaces), set `builtins:` on each
space instead.

`hidden_on_phone: true` hides the row when the browser window is narrower
than 768 pixels, where the sidebar opens as a drawer. That covers phones, and
also a desktop window made that narrow. Wider windows keep the row. It applies
to every user. With `permission:` on the same entry, the row is shown only to
users who hold the permission, and to nobody on a phone. Keyboard shortcuts are of little use on a
phone, so this hides the Shortcuts button there:

```yaml
builtins:
  shortcuts: { hidden_on_phone: true }
```

Hiding the Shortcuts button does not turn off the `?` key, which still opens
the keyboard shortcuts help.

A portal whose customers have nothing to set on the Settings page can show
the button only to staff, and leave out About:

```yaml
builtins:
  settings: { permission: "settings:edit" }
  about: { hidden: true }
```

The Settings page stays reachable by URL. A user without `settings:edit`
sees only their own preferences there (see [Settings Page](#settings-page)).

When the Search row is hidden, the `/` shortcut to the search page is off too,
also where `hidden_on_phone` hides it.
When every row is hidden, the pinned band is left out.

On a page load the sidebar shows no rows until the sidebar endpoint has
answered, so the built-in rows do not flash up before the space's own
navigation. If the endpoint fails, the built-in rows are shown.

`permission:` here works like [`permission:` on a navigation
entry](#hiding-entries-a-user-cannot-act-on-permission), including the
behaviour without `acl.yaml`, where every row is shown. Both settings only
tidy the sidebar. The pages behind the rows stay reachable by URL, under the
normal ACL, and the configuration is not a secret: `/api/v1/_config` serves it
to every user.

The sidebar endpoint names the rows it leaves out for the current user in
`hidden_builtins`, for example `"hidden_builtins": ["search", "analysis"]`. The
field is absent when every row is shown. It names the rows with
`hidden_on_phone: true` in `phone_hidden_builtins`, and the browser leaves them
out on a phone-sized screen. That field is absent when no row sets it.

### Placing Search and Analysis in the navigation

A navigation entry with `search: true` or `analysis: true` puts that page
where you want it, at the top level or inside a group. The sidebar then leaves
the pinned row out, so the page appears once:

```yaml
navigation:
  - label: "Tickets"
    list: tickets
  - group: "Tools"
    items:
      - label: "Search"
        search: true
      - label: "Checks"
        analysis: true
        permission: admin:read
```

This applies per navigation: with [spaces](#spaces), a space that places
Search loses only its own pinned row. A space home does not count as placing
the row. A `builtins:` entry for a row the same navigation places fails to
load, because the pinned row is never drawn. An entry that sets `search:` or
`analysis:` next to another destination, or on a group, also fails to load. To limit who sees the placed
entry, set `permission:` on it; users without the permission then find the
page in neither place, though it stays reachable by its address and the `/`
key still opens Search.

## Spaces

A space is a named entry point onto the same graph. Each space has its own
sidebar navigation, an optional home page and its own Create menu. A user
switches between spaces in the sidebar. All spaces share one schema and one set
of entities, so an entity opened from one space is the same entity in another.

Set `primary_for` to the entity types that prefer this space when opened
from a mixed list. Clients can show the space's `short_label` or full label in mixed
lists. Use the ordinary type label if the space is unavailable to the viewer.
These preferences leave navigation permissions and Create menus unchanged.
Each type must exist and can have at most one primary space.

```yaml
spaces:
  - id: projects
    label: "Atlas Projects"
    short_label: Projects
    primary_for: [task]
    icon: folder
    home: { list: tasks }
    create: [task, project]
    navigation:
      - label: "Tasks"
        list: tasks
      - group: "Planning"
        items:
          - label: "Projects"
            list: projects
  - id: isms
    label: "ISO 27001"
    permission: isms:use
    create: [risk, control]
    navigation:
      - label: "Risks"
        list: risks
```

| Field        | Required | Description |
| ------------ | -------- | ----------- |
| `id`         | yes      | Lowercase name used in URLs. It starts with a letter and has at most 32 letters, digits, `-` or `_`. Unique across spaces |
| `label`      | yes      | The name the switcher shows |
| `icon`       | no       | An [icon name](#icon-names), as on a navigation entry |
| `permission` | no       | Hide the space from the switcher for users who lack this ACL permission |
| `home`       | no       | The page the space opens on: one navigation destination |
| `create`     | no       | Entity types the Create menu offers in this space, in order |
| `after_create` | no     | `open` (default) or `stay`: where the app goes after a create; see below |
| `quick_create` | no     | Up to three quick create actions; see below |
| `navigation` | no       | The space's sidebar, in the same shape as [Navigation](#navigation) |
| `builtins`   | no       | Hide or gate the built-in sidebar rows in this space; see [Built-in sidebar rows](#built-in-sidebar-rows-builtins) |

`spaces:` is a list, and its order is the order of the switcher.

**`spaces:` replaces the top-level `navigation:`.** A config with a non-empty
`navigation:` and `spaces:` fails to load. Move the navigation into a space. A
config without `spaces:` works exactly as before.

**Navigation inside a space** takes every key a top-level entry takes, with the
same rules: groups, icons, `permission:`, `open: flyout` and `status:`. A config
error in a space names it, for example
`spaces[crm]: navigation: references unknown list "contacts"`.

**`home:`** names one destination, written like a navigation entry:
`{ list: tasks }`, `{ kanban: board }`, `{ page: tickets }`, `{ dashboard: true }`,
`{ dashboard: sales }` (a [named dashboard](#named-dashboards-dashboards)),
`{ search: true }` and so on. It cannot be a group or an action, and it does not take `status:`,
`open:` or `permission:`. Without `home:`, the space opens on the first entry
in its navigation that the user can see and that opens a page, so actions are
skipped. With no such entry, it opens on the dashboard.

**`quick_create:`** lists up to three create actions that a phone shows as a
"+" on its Home tab. Each names a `type` from the space's `create:` and may
give a `label`. Without a label the action reads "New" and the type's label.
The same rule as the Create menu decides who sees each action.

```yaml
spaces:
  - id: projects
    create: [task, project]
    quick_create:
      - type: task
        label: "New task"
```

**`create:`** lists entity types that must exist in the schema. The Create menu
offers a type only when the user may create it and a create form exists for
it, the same rule as inline creation from a relation field. On an entity page
the menu offers fewer types; see [Entity pages](#entity-pages).

The menu lists the types in `create:` order, except that the types the page
shows come first. A separator divides them from the rest, which keep their
order. Which types a page shows:

| Page                       | Types that come first                   |
| -------------------------- | --------------------------------------- |
| List                       | The list's entity type                  |
| Kanban board               | The board's entity type                 |
| Calendar                   | The entity types of its sources         |
| Gantt                      | The entity types of its sources         |
| Page tab                   | The types of the view the tab shows     |
| Any other page             | None: the menu keeps `create:` order    |

When a page shows several types, they come first in `create:` order, not in
the view's own order. A type the space does not create is not added. On an
[entity page](#entity-pages) (a page with `entity_type:`) the menu first
narrows to the types it can link, then orders them by the open tab. The
entity view (`/entity/<type>/<id>`) and documents keep `create:` order. There
is no setting for this.

**`after_create:`** says where the app goes after an item is created from
the space's Create menu or from the "+" of a sidebar group:

| Value            | After a create                                                   |
| ---------------- | ---------------------------------------------------------------- |
| `open` (default) | The new item's page opens                                         |
| `stay`           | The current page stays and refreshes. A message names the new item and has an Open button |

Both values create in a dialog over the current page. This is a different
setting from a section's `create: { flow: }`, which chooses between that
dialog (`modal`) and a full-page form (`page`).

```yaml
spaces:
  - id: projects
    label: "Projects"
    create: [task, project]
    after_create: stay
```

**`permission:`** keeps a space out of the switcher of a user who does not hold
the permission. It works like `permission:` on a navigation entry. It is a
convenience, not a security control: the lists and entities of a hidden space
stay reachable by URL, under the normal ACL.

**Links stay in the space.** Inside a space every link the app renders carries
`/s/<space>/`: links in lists, tables, relation cards, markdown entity
references and suggestions. A link opened in a new tab or copied opens the same
page in the same space.

**The app root** (`/`) opens the home of the current space: the space the user
is in, else the space this browser was last in, else the first space the user
may see. Without `spaces:` the root opens the dashboard. `/dashboard` always opens the dashboard.

**An unknown address** shows a "Page not found" page with a link to the home
page, with or without a space prefix. `/login` opens the home page, and
`/s/<space>/login` the home of that space: the app only runs for a signed-in
user, and the server or the proxy in front of it handles signing in.

A portal for customers next to a back office for staff, where each group lands
in its own space:

```yaml
spaces:
  - id: staff
    label: "Back office"
    permission: staff:manage
    home: { list: accounts }
    navigation:
      - label: "Accounts"
        list: accounts
  - id: portal
    label: "My account"
    permission: portal:use
    home: { dashboard: true }
    builtins:
      search: { hidden: true }
      flow_tasks: { hidden: true }
      flow_runs: { hidden: true }
      analysis: { hidden: true }
    navigation:
      - label: "Invoices"
        list: my_invoices
```

A customer who holds only `portal:use` opens the app root and lands on the
portal's home, with no Search, flow or Analysis rows. Staff land in the back
office and keep every row.

### The current space

The sidebar endpoint takes the space as a parameter:
`GET /api/v1/_sidebar?space=projects`. The server picks the current space in
this order:

1. The requested space, when it exists and the user may see it.
2. Otherwise the first space in config order that the user may see.
3. When the user may see no space, there is no current space and the
   navigation is empty.

With spaces configured, the response has three more fields:

```json
{
  "spaces": [
    { "id": "projects", "label": "Atlas Projects", "icon": "folder", "home": "/list/tasks" },
    { "id": "isms", "label": "ISO 27001", "home": "/list/risks" }
  ],
  "space": "projects",
  "create": [
    { "type": "task", "label": "Task", "form": "task_form" }
  ],
  "navigation": [ ... ]
}
```

- `spaces` lists the spaces the user may see, in config order. `home` is the
  page the space opens on, as a path without the space prefix.
- `space` is the id of the current space.
- `create` is the current space's Create menu. It is left out when empty.
- `after_create` is `"stay"` when the current space sets `after_create: stay`.
  It is left out otherwise.
- `navigation` is the current space's navigation, filtered as usual.

Without `spaces:` none of these fields appear.

### Status keys in a space

A [status indicator](#status-indicators) inside a space has a key that starts
with the space id and a colon: `crm:2.1` is the second item of the third entry
in the `crm` space. Top-level keys keep their form (`2.1`).
`GET /api/v1/_nav_status?space=crm` counts only the entries of the space the
sidebar would pick for the same parameter.

The keys of [generated items](#generated-items-items_from) follow the same
scheme, and `GET /api/v1/_nav_items?space=crm` takes the same parameter.

## Pages

A page shows several views of one subject as tabs. A board, a table and a
timeline of the same tickets can sit on one page, and the user switches between
them in the header.

```yaml
pages:
  tickets:
    label: "Tickets"
    icon: flag
    tabs:
      - id: board
        label: "Board"
        kanban: ticket-board
      - id: table
        label: "Table"
        list: tickets
      - id: timeline
        label: "Timeline"
        gantt: roadmap
      - id: triage
        label: "Triage"
        list: untriaged
        permission: tickets:triage

navigation:
  - page: tickets
```

`pages:` is a map from page id to page. The id is used in URLs. It starts with a
lowercase letter and has at most 32 lowercase letters, digits, `-` or `_`.

| Field   | Required | Description |
| ------- | -------- | ----------- |
| `label` | yes      | The page title in the header, and the sidebar label of a `page:` entry that sets none |
| `icon`  | no       | An [icon name](#icon-names), used by a `page:` entry that sets none |
| `header` | no      | Markdown for a client to show below the page title, above the tabs, as on a [list](#lists) |
| `tabs`  | yes      | The views of the page, in tab order. At least one |
| `entity_type` | no | Makes the page an [entity page](#entity-pages) for entities of this type |
| `badge` | no       | On an entity page, a property of the entity shown beside the title |
| `mode`  | no       | `tabs` (the default) or `steps`. See [Steps and present mode](#steps-and-present-mode) |

Each tab names exactly one view:

| Field        | Required | Description |
| ------------ | -------- | ----------- |
| `id`         | yes      | The tab's name in the URL, in the same shape as a page id. Unique within the page |
| `label`      | yes      | The tab's text |
| `icon`       | no       | An [icon name](#icon-names) shown before the label |
| `permission` | no       | Hide the tab from users who lack this ACL permission |
| `list`, `kanban`, `calendar`, `gantt`, `document` | one of | The view the tab shows, by name |
| `dashboard`  | one of   | `true` shows the default dashboard; a name shows a [named dashboard](#named-dashboards-dashboards) |
| `scope`      | on an entity page | How the tab narrows its view to the page's entity. See [Entity pages](#entity-pages) |
| `prompt`     | no       | On a steps page, the question shown above the view. See [Steps and present mode](#steps-and-present-mode) |

### Entity pages

An entity page shows one entity, for example one project with a board, a table
and a timeline of its work. Set `entity_type:` to the type of that entity. Each
tab then shows only what belongs to it.

```yaml
pages:
  project:
    entity_type: project
    label: Project
    badge: health
    tabs:
      - { id: board, label: Board, kanban: task_board, scope: { relation: contains, direction: outgoing } }
      - { id: table, label: Table, list: open_tasks, scope: { relation: contains, direction: outgoing } }
      - { id: timeline, label: Timeline, gantt: portfolio, scope: root }
```

The header shows the entity's title. `label:` is the page's name in error
messages, and the title while the entity loads. `badge:` names a property of
the entity. Its value is shown beside the title, drawn the way a form shows
that property. A client shows the type's
[`notice:`](schema.md#entity-notice), if it has one, below the title and
before the page's `header:`.

A user who may update the entity can change the badge from the header: it is a
picker, like the same property on the detail page, and a change saves only
that property. A "⋯" menu beside the title offers Details, which opens the
entity in the side panel for editing, and Open full page.
It offers Delete to a user who may delete the entity; after a delete the space's
home opens. A user who may not write sees the same header, read-only.

Every tab of an entity page needs a `scope:`:

- A `list:` or `kanban:` tab takes `{ relation, direction }`. The tab shows the
  rows the entity reaches over that relation. `direction` is seen from the
  page's entity, as in view sections: `outgoing` shows the targets of the
  entity's `relation` edges, `incoming` shows their sources. It may be left out
  when the relation connects the two types one way only. The list's own
  filters, `query_scope:` and the user's filters still apply, and so does
  `group_by:`. The rows are always a subset of what the user may read.
- A `list:` or `kanban:` tab can also take `{ along, max_depth }` to show rows
  further away than one relation. See [Rows along a path](#rows-along-a-path).
- A `gantt:` tab takes `scope: root`. The timeline starts at the entity. The
  entity's type must be one of the timeline's `sources:`, and one of its
  `hierarchy:` relations must start from that type.
- A `document:` tab takes `scope: root`. It renders the document for the
  entity. The document's `entity_type:` must be the page's type.
- A `dashboard:` tab takes `scope: root`. It names an
  [entity dashboard](#entity-dashboards), whose `entity_type:` must be the
  page's type. Each card counts only the rows the entity reaches.
- A `detail: true` tab takes `scope: root`. It shows the entity in its type's
  detail view, the same screen as `/entity/<type>/<id>`, with its actions.
  A page has at most one detail tab.
- An entity page cannot show a calendar or the default dashboard.

#### Rows along a path

A `list:` or `kanban:` tab can show rows that are more than one relation away
from the page's entity. Name the relations to follow in `along:`. A relation
with a `*` after its name is followed zero or more times, so it reaches
children, their children, and so on.

An initiative page, for example, can list the tasks of every project under the
initiative, with all their subtasks:

```yaml
pages:
  initiative:
    entity_type: initiative
    label: Initiative
    tabs:
      - { id: tasks, label: All tasks, list: open_tasks,
          scope: { along: [contains, has-task, subtask*], max_depth: 6 } }
```

- `along:` lists relation names in the order they are followed, starting at
  the page's entity. The syntax is the one of an
  [`along:` roll-up](schema.md#roll-up-properties). A relation is followed from
  its `from` side to its `to` side. When the step before it can only stand on
  the relation's `to` side, it is followed the other way. Use the relation's
  `inverse:` name to follow it against its direction explicitly.
- `max_depth:` is the most relations one path may follow, from 1 to 32. It is
  required when a segment has a `*`. Without a `*` it defaults to the number of
  segments.
- The rows are the entities of the tab's type that the path reaches with its
  last segment, or with an earlier segment that only `*` segments follow. An
  entity reached by two paths shows once. A cycle ends.
- The tab's type may not appear earlier on the path. `[has-task, blocks]` on a
  project page is refused for a task list, because the project's own tasks
  would be mixed with the tasks they block.
- Each entity on the way is checked with the user's read access. The path
  stops at an entity the user may not read, so nothing below it shows or
  counts. An entity with no version in the user's [world](#worlds-in-the-web-app-and-api) also stops
  the path.
- The list's filters, `query_scope:`, `condition:`, sort and grouping apply as
  on a one-relation tab. The rows are not in relation order.
- A path follows identity-scoped relations only. A content-scoped or symmetric
  relation is refused when the configuration loads, and so is a list with more
  than one entity type.
- A path that would reach more than 50,000 entities, or follow more than
  50,000 edges from one entity in one step, is refused with `422
  read_too_large` rather than shown in part.
- A row created on the tab is linked to the page's entity when its first
  segment reaches the tab's type and the path may end there, as with
  `[subtask*]` on a task page. Otherwise the new row is not linked.

A card of an [entity dashboard](#entity-dashboards) takes the same `scope:`.

#### The detail screen as a page

Set `replaces_detail: true` on an entity page with a detail tab to make it the
type's detail screen. Every link to an entity of that type then opens the
page on its detail tab: links in tables, cards and search, and the "Open full
page" link of the side panel. The URL's query goes along, so a world and the
list a user came from are kept. Add `?plain=1` to `/entity/<type>/<id>` to see
the plain screen.

One page per entity type may set `replaces_detail`. A user who may not see the
detail tab (its `permission:`) gets the plain screen.

A cluster, for example, shows its details and a board of its comments:

```yaml
pages:
  cluster:
    entity_type: cluster
    label: Cluster
    replaces_detail: true
    tabs:
      - { id: detail, label: Details, detail: true, scope: root }
      - { id: comments, label: Comments, kanban: cluster_comments,
          scope: { relation: valt-onder, direction: incoming } }
```

A DPIA page, for example, can walk from the report to its figures:

```yaml
pages:
  dpia:
    entity_type: dpia
    label: DPIA
    mode: steps
    tabs:
      - { id: report, label: Report, document: dpia_report, scope: root }
      - { id: figures, label: Figures, dashboard: dpia_figures, scope: root }
```

### Rows in relation order

When a tab's relation is [orderable](schema.md#ordered-relations-orderable)
on the tab's side, the tab shows its rows in the order of the page entity's
edges. An `outgoing` tab shows the entities the page entity links to, in
`_order_out` order. An `incoming` tab shows the entities that link to the page
entity, in `_order_in` order. This order replaces the list's `default_sort:`. A
user who may update the edges can change the order:

- **List tab.** Each row has a handle. Drag the handle above or below another
  row, or focus it and press the up or down arrow key. Moving the top or bottom
  row of a page with an arrow key moves it onto the next or previous page.
- **Board tab.** Drag a card above or below another card. A card dropped in
  another column moves to that column first and then takes its place. A move
  with the keyboard still picks a column only.

The same order shows on the entity's detail page, in a `display: table`
section whose rows come from one non-recursive `follow:` or `follow_incoming:`
from `entry`. A
section with `sort:`, `group_by:` or `display: nested`, or whose collection
more than one rule writes, keeps its usual order.

The order applies only while nothing else orders the rows. A sort the user
picks in a column header, or a grouping, shows the rows in that order instead,
and the handles disappear until it is cleared. These limits also apply:

- A board with `swimlanes:` cannot be reordered.
- A user who may not see the order property (`_order_out`, or `_order_in` on
  an incoming tab) does not see the relation order, and has no handles.
  Ordering by a value the user may not read would reveal it.
- On an incoming tab, a move may renumber the edges of every source the user
  can see. So the user needs update permission on all of those edges, not only
  on the row they move. Without it the tab shows the order but has no handles.

A row created from a list or board tab, with New or a section's Add, is linked
to the page's entity over the tab's relation, so it appears in the tab. When
that link fails, a message names the new row so it can be linked by hand.

An item created from the space's Create menu while an entity page is open is
linked the same way. This also works on a timeline tab, which has no New
button. There, the link is a `hierarchy:` relation of the timeline that starts
at the page's entity type and ends at the created type, and that type must be
one of the timeline's `sources:`. In the example above, if the `portfolio`
timeline has `hierarchy: [contains]` and draws tasks, Create > Task on any tab
of a project page links the new task with `contains`.

The relation for a created type is chosen as follows:

1. When the open tab has one relation for the type, it is used. When it has
   two, no link is made.
2. When the open tab has none, the page's single relation for that type is
   used, from any tab.
3. When the page has two different relations for the type, or none, no link
   is made. rela does not guess which one the author meant. The same relation
   in two directions counts as two.

The relation is chosen when the create dialog opens. Each item made with
"Create & add another" is linked too. With
[`after_create: stay`](#spaces) the page stays open and the tab shows the new
item; otherwise the new item's page opens.

On an entity page, the Create menu offers only the types it can link by these
rules. A type for which no link is made is left out, so the offer can change
from tab to tab. A type the page links over two different relations is also
left out, unless the open tab has one of them. To create it, open such a tab,
or create it outside the entity page. When no type can be linked, the Create
button is hidden, as it is in a space without `create:`. Until the page's
entity has loaded, the button is shown as busy and does not open. Outside an
entity page the menu offers every type of the space.

An entity page is not a navigation destination: a `page:` entry or a space's
`home:` that names one is a config error. It opens from an entity, by URL.

### Steps and present mode

A page with `mode: steps` shows its tabs as numbered steps instead of a tab bar.
Use it for a session that walks through several views in order, such as a
workshop: first collect risks in a list, then place them on a board, then add
measures.

```yaml
pages:
  dpia:
    label: "DPIA workshop"
    entity_type: dpia
    mode: steps
    tabs:
      - id: risks
        label: "Pre-mortem"
        list: risks
        scope: { relation: has-risk }
        prompt: "It is a year from now and this went wrong. What happened?"
      - id: matrix
        label: "Risk matrix"
        kanban: risk-matrix
        scope: { relation: has-risk }
        prompt: "How likely is each risk, and how bad would it be?"
      - id: measures
        label: "Measures"
        list: measures
        scope: { relation: has-measure }
```

The step bar above the view shows:

- the steps, numbered, with the current one marked. Each step is a link;
- **Back** and **Next**, which open the previous and the next step;
- **Present**, which enters present mode.

Each step has its own URL, as a tab has, so the browser's back button returns to
the previous step. A step hidden from the user by `permission:` is left out, and
the numbers follow the steps the user sees.

`prompt` is the question the step puts to the room. It is shown as a large
heading above the view. It is plain text of at most 280 characters, on one line,
and is only allowed on a steps page.

**Present mode** is for a screen the whole room reads. It hides the sidebar and
the suggestion card, and enlarges the view. In present mode:

- **Full screen** asks the browser to fill the screen. Press Esc to leave it.
- **PageDown** and **PageUp** open the next and the previous step, so a
  presentation clicker works. Outside present mode these keys scroll as usual.
- **Exit** leaves present mode.

Present mode is part of the URL: `?present=1` at the end of a step's URL opens it
in present mode, and moving between steps keeps it. On a page without
`mode: steps`, `?present=1` does nothing.

Present mode changes only what the screen shows. Every view in it reads and
writes with the user's own permissions, as it does outside present mode.

#### One row at a time

`walk: true` on a list step shows the list's rows one at a time instead of the
whole list. Use it for a step such as "for each processing activity, answer
these questions".

```yaml
      - id: each-risk
        label: "Each risk"
        list: risks
        scope: { relation: has-risk }
        walk: true
        prompt: "Who owns this risk?"
```

The step shows the row's own detail view, where the user edits it as usual.
Above it are the row's position, such as "3 of 8", and **Previous row** and
**Next row** links to the neighbouring rows. The rows, their order and their count
are those of the list: its `condition:`, `filters:`, `sort:`,
`query_scope:` and the step's `scope:` all apply. A row the user may not see is
not shown and not counted.

The row on screen is part of the URL, as `?item=<id>`. A step opened without
`?item=` opens its first row. A link to another step drops `?item=`. If the row
in the URL is not in the list, for example because it was removed or changed,
the step says so and links to the first row.

In present mode, **PageDown** and **PageUp** move through the rows first. After
the last row, PageDown opens the next step; before the first row, PageUp opens
the previous step. A walking step opened that way starts at its first row.

`walk` is only allowed on a list step of a steps page.

#### Marking a step done

`done_when` on a list step is a condition that marks the step done. When the
condition holds for every row of the step's list, the step's number shows a
check. It uses the same expression language as a list's `condition:`, with
`entity` for the row.

```yaml
      - id: owners
        label: "Owners"
        list: risks
        scope: { relation: has-risk }
        done_when: "entity.owner ~= nil"
```

A step is done when its list has at least one row and every row matches. An
empty list is not done. The check is advice only: **Next** works whether a
step is done or not.

The check is computed for each user over the rows that user can see, so it
never reveals a row the user may not see. A property the user may not see
counts as empty. On a page opened in a world (`?world=`), the rows judged are
the faces the page shows in that world. The SPA reads it from
`GET /api/v1/_page_status?page=<id>`, with `&entity=<id>` on an entity page
and `&world=<name>` on a page opened in a world,
which answers `{"steps": {"<tab>": {"done": true}}}`. A step without
`done_when`, or one the user cannot see, is left out. The sidebar only says
that a step has a check (`done_check`), never whether it holds.

`done_when` is only allowed on a list step of a steps page. A condition that
does not compile is a config error.

### Linking to a page

`page: <id>` is a navigation destination like `list:` or `kanban:`. It works in
the top-level `navigation:`, in a space's `navigation:` and in a space's
`home:`. The entry takes `label:`, `icon:`, `permission:` and `status:` as
usual. Without its own `label:` or `icon:`, the entry uses the page's.

A `status:` rule on a page entry counts the rows of the page's first tab, so
that tab must be a list. The sidebar highlights the page entry on every tab of
the page.

### URLs

A tab has its own URL: `/p/<page>/<tab>`, or `/s/<space>/p/<page>/<tab>` inside
a space. A bookmark or a reload opens the same tab. `/p/<page>` and a tab id
that does not exist open the first tab the user can see. A page id that does not
exist shows a "Page not found" message.

Switching tabs adds a step to the browser history, so Back returns to the
previous tab. The new tab opens without the old tab's sort, filters or
selection. Opening an entity or a form from a tab and pressing Back or Cancel
returns to the tab.

Every view on a page keeps its own URL as well. `/list/tickets` still opens the
list on its own, without the tab bar.

An entity page has the entity's id between the page and the tab:
`/p/<page>/<entity>/<tab>`, or `/s/<space>/p/<page>/<entity>/<tab>` inside a
space. `/p/<page>/<entity>` opens the first tab. When the entity does not exist,
or the user may not read it, the page shows "Not found" and no tab.

A tab of an entity page reads its rows with three extra parameters on the list
endpoint: `scope_page`, `scope_tab` and `anchor` (the entity's id). The
relation and direction come from the config, never from the request. An unknown
page or tab, or a tab that shows another type, is a `400`. An anchor that does
not exist, that the user may not read, or that is of another type gets the same
`404` as an entity that does not exist. Export and the entity view's
previous/next buttons carry the same parameters, so they walk the tab's rows.

### Tabs a user cannot see

A tab with `permission:` is left out for users who lack the permission. When
one tab is left, the tab bar is hidden and the page shows that view alone. A
page with no tab left is hidden from the sidebar. Like `permission:` on a
navigation entry, this is a convenience, not a security control: the view stays
reachable by its own URL, under the normal ACL.

`rela acl audit` counts a tab's `permission:` as used.

### Errors

A config error on a page names the page, the tab and the key, for example
`pages[tickets].tabs[board]: references unknown kanban "ticket-boards"` or
`pages[tickets].tabs[triage]: names more than one view (set one of list, kanban,
calendar, gantt, dashboard or document)`.

### The sidebar response

`GET /api/v1/_sidebar` has a `pages` field when `pages:` is configured. It
holds every page, keyed by id, with the tabs this user can see in config order:

```json
{
  "pages": {
    "tickets": {
      "label": "Tickets",
      "icon": "flag",
      "tabs": [
        { "id": "board", "label": "Board", "view": "kanban", "target": "ticket-board" },
        { "id": "table", "label": "Table", "view": "list", "target": "tickets" }
      ]
    }
  }
}
```

An entity page also has `entity_type` and, when set, `badge`. Each of its tabs
has `scope`: `"relation"` with the `relation` and the resolved `direction`, or
`"root"`. `links` lists, per entity type, the relation a new item of that type
is linked over. A list or board tab has at most one entry. A timeline tab has
one per hierarchy relation and child type. A tab without links leaves it out. The Create menu reads these to link a new
item, and to choose which types it offers once the page's entity has loaded:

```json
{
  "pages": {
    "project": {
      "label": "Project",
      "entity_type": "project",
      "badge": "health",
      "tabs": [
        {
          "id": "board", "label": "Board", "view": "kanban", "target": "task_board",
          "scope": "relation", "relation": "contains", "direction": "outgoing",
          "links": [{ "type": "task", "relation": "contains", "direction": "outgoing" }]
        },
        {
          "id": "timeline", "label": "Timeline", "view": "gantt", "target": "portfolio", "scope": "root",
          "links": [{ "type": "task", "relation": "contains", "direction": "outgoing" }]
        }
      ]
    }
  }
}
```

`GET /api/v1/_config` serves `pages:` as configured, with every tab.

A group with [`items_from`](#generated-items-items_from) has three more fields
and no `items`: `items_key` names its entries in `/api/v1/_nav_items`,
`items_list` is the list behind it, and `items_page` is the page an entry
opens. `items_child_page` is the page a child entry opens, under the same rule
as `items_page`. `items_page` is left out when the user can see no tab of that page; the
entries then open the entity's detail view. A group with `create: true` has
`items_create` (`type`, `label`, `form`) when the user may create the type and a
form resolves for it. The create endpoint checks access again.

## Account menu

The account menu shows who is signed in and links to the pages of the login
proxy in front of rela. rela does not own login. The proxy owns the session,
so rela only shows what it knows and links to the proxy's pages.

The menu takes its data from three places:

| What | Source |
| ---- | ------ |
| User id, email, org, roles | The verified identity assertion. See GUIDE-server-security, "Verified JWT identity". |
| Display name and avatar | The user's own entity in the graph. |
| Sign out, account, switch org, admin | The `account:` block below. |

### The `account:` block

```yaml
account:
  sign_out: /auth/logout
  account: /admin/account
  switch_org: /auth/select-tenant
  admin: { url: /admin/, role: org-admin }
  avatar_property: photo
```

| Key | Description |
| --- | ----------- |
| `sign_out` | The proxy's sign-out page. |
| `account` | The proxy's page where users manage their own account. |
| `switch_org` | The proxy's org picker. |
| `admin.url` | The proxy's administration page. Required when `admin` is set. |
| `admin.role` | Show the admin link only to users whose asserted `roles` claim contains this role. Leave it out to show the link to everyone. |
| `avatar_property` | The property on the user's entity that holds a photo. |
| `contact` | Who to ask when the workspace is suspended, archived or missing, such as `Email support@example.com`. Plain text of at most 200 characters, shown instead of the default text. |
| `contact_email` | An email address shown after the contact text as a mail link, such as `support@example.com`. It must be a bare address, without a name or angle brackets. |
| `suspended_text` | The explanation on the page for a suspended workspace. Plain text of at most 500 characters, shown instead of the default text. |
| `archived_text` | The explanation on the page for an archived workspace. Plain text of at most 500 characters, shown instead of the default text. |
| `read_only_text` | The text of the banner in a read-only workspace. Plain text of at most 500 characters, shown instead of the default text. |

Every key is optional. A link you leave out is not shown. An unknown key is a
load error, so a typo such as `signout:` cannot silently drop a link.

### Every link must be a page

Each link opens a page the proxy owns. It must never point at a proxy API
endpoint. rela renders the links as plain links and never calls the proxy
itself. If signing out needs a CSRF token or a confirmation step, the proxy's
page handles that. rela never sees the proxy's CSRF token.

Each link must be one of these:

- a path on the same host that starts with a single `/`, such as
  `/oauth2/sign_out`;
- an absolute `https://` URL.

rela rejects anything else when it loads the config, and names the key in the
error. That covers `javascript:`, `data:` and `http:` URLs, a
protocol-relative `//host/...`, and a relative path without a leading slash.

`admin.role` is a display filter, not access control. It hides the link from
users who cannot use the page. The proxy's admin page must check permissions
itself. The link targets are not secret: `app.yaml` is config, and a user
who types the URL gets whatever the proxy allows.

### Examples

An OIDC identity proxy that serves its own pages on the same site:

```yaml
account:
  sign_out: /auth/logout          # a GET confirmation page
  account: /admin/account
  switch_org: /auth/select-tenant
  admin: { url: /admin/, role: org-admin }
```

oauth2-proxy has a sign-out page and no account or org pages:

```yaml
account:
  sign_out: /oauth2/sign_out
```

Pomerium:

```yaml
account:
  sign_out: /.pomerium/sign_out
```

### Display name and avatar

rela reads the user's own entity for the display name and the avatar. That is
the entity the principal resolves to: the entity found through acl.yaml's
`principal_property`, or an entity whose id is the user id itself (for
example `RELA_DEV_USER=PERS-JV`). When acl.yaml sets `user_entity_type`,
only an entity of that type counts.

rela reads this entity through the same access rules as every other read. If
the user may not read their own entity, rela sends no name or avatar, and the
menu falls back to the user id.

`avatar_property` names a property of type `file` or `string`:

- A `file` property is served through the attachment endpoint, with the same
  access rules as the entity. If the property holds several files, the first
  is used.
- A `string` property holds an image URL. rela uses it only when it is a path
  starting with a single `/` or an `https://` URL. Any other value is ignored.

rela checks `avatar_property` when it loads the config. The property must be a
`file` or `string` property of some entity type. When acl.yaml sets
`user_entity_type`, it must be a property of that type.

### `GET /api/v1/_me`

The SPA reads the menu's data from this endpoint. The response describes the
user making the request:

```json
{
  "user": "PERS-ABC123",
  "email": "a@example.com",
  "org": {"id": "o1", "slug": "acme", "name": "Acme"},
  "roles": ["editor"],
  "person": {"type": "person", "id": "PERS-ABC123", "title": "Ada Lovelace",
             "avatar": "/api/v1/persons/PERS-ABC123/_attachments/photo/ada.png"},
  "links": {"sign_out": "/auth/logout", "account": "/admin/account",
            "switch_org": "/auth/select-tenant", "admin": "/admin/"}
}
```

- `user` is always present.
- `email`, `org` and `roles` come from the verified assertion. Each is left out
  when the assertion does not carry it. `org` needs an `org_id`; `org.name`
  needs an `org_name`. `roles` are the role names in the token, not rela's
  acl.yaml roles.
- `person` is left out when the user has no entity or may not read it.
  `avatar` is left out when there is no usable value.
- `links` holds the configured links that apply to this user, and is left out
  when none do.

With no proxy, or a proxy that sends only `sub`, the response is just
`{"user": "..."}` plus whatever the person entity supplies.

This data is for display only. Authorization keeps using the verified
identity on every request.

## Actions

Actions define quick operations that can be triggered from list views, the sidebar, or an
entity's detail page. An action either mutates entity properties declaratively (`set`) or runs a
Lua script (`script`).

### Defining Actions

Actions are defined at the top level of `app.yaml`:

```yaml
actions:
  resolve-ticket:
    label: "Resolve"
    key: "r"
    set:
      status: resolved

  close-ticket:
    label: "Close"
    key: "c"
    confirm: true
    set:
      status: closed

  run-checks:
    label: "Validate"
    key: "v"
    script: validate-ticket.lua
    params:
      strict: "true"
```

### Action Fields

| Field         | Type   | Description                                                     |
| ------------- | ------ | --------------------------------------------------------------- |
| `label`       | string | Display text (required when referenced by a list)               |
| `key`         | string | Keyboard shortcut — single lowercase letter or digit (required when referenced by a list) |
| `description` | string | Optional description                                            |
| `set`         | map    | Property key-value pairs to set on the entity (mutually exclusive with `script`) |
| `script`      | string | Lua script path, relative to the `actions/` directory (mutually exclusive with `set`) |
| `params`      | map    | Static key-value parameters from config, exposed as `rela.params` (values must be strings — quote them in YAML) |
| `confirm`     | bool or string | Show a confirmation dialog before a list, list-button or detail-page action runs (default: `false`). A string is the dialog text. An unquoted `yes`, `no`, `on`, `off`, `y` or `n` is refused, also in a block scalar (`\|` or `>`); quote it or tag it `!!str` to show it as text. The sidebar does not ask |
| `available_on`| map    | Offer the action on detail pages — see [Actions on the detail page](#actions-on-the-detail-page). Requires `script` or `llm` |
| `when`        | string | Predicate that must hold for the entity. Requires `available_on` |
| `style`       | string | `danger` draws the button on the detail page as a destructive action. See [Order and style](#order-and-style-on-the-detail-page) |
| `order`       | int    | Position among the detail page's actions: lower first. See [Order and style](#order-and-style-on-the-detail-page) |
| `permission`  | string | Global named permission the caller must hold to run the action from a list, a list button, the sidebar, a next-action offer or a detail page |
| `request`     | map    | Opt into request-scoped execution — see [Request-scoped actions](#request-scoped-actions). Requires `script` |
| `capabilities`| map    | Ambient capability grant (`http`, `ai`, `write_file`, named `secrets`). Omitting it grants none |
| `allow_acl_bypass` | string | `write` gives the script `admin.update_entity` inside `rela.bypass_acl`. See [Elevated updates](#elevated-updates). Requires `script`, `permission` and `elevated_updates` |
| `elevated_updates` | map | Type to list of properties that `admin.update_entity` may set. Requires `allow_acl_bypass: write` |
| `llm`         | map    | Ask an AI model to propose changes to the entity — see [AI actions](#ai-actions-llm). Mutually exclusive with `set` and `script` |

Each action must have exactly one of `set`, `script` or `llm`.

`params` is **static config**, not runtime context: the values come from
`app.yaml` and are the same for every invocation. The selected
entity (for list actions) is exposed separately via the `entity` global —
see [Lua Action Scripts](#lua-action-scripts).

### Using Actions in Lists

Reference action IDs in a list's `actions` field to make them available as keyboard shortcuts
on selected rows:

```yaml
lists:
  all_tickets:
    entity_type: ticket
    title: "All Tickets"
    columns:
      - property: title
        link: detail
      - property: status
    actions: [resolve-ticket, close-ticket]
```

When a list has actions, the configured keyboard shortcuts appear in the list's toolbar.
Select one or more rows, then press the shortcut key to apply the action to all selected entities.

### Using Actions in Navigation

Reference an action ID in a navigation entry to render it as a sidebar button:

```yaml
navigation:
  - label: "Run Checks"
    action: run-checks
```

When clicked, the action executes. If the action script returns a `redirect`, the UI navigates
to that path. If it returns a `message`, a toast notification is shown.

### Moving items into a list (`assign`)

`assign` names what an item gets when it enters a list: property values and
relations. Three things apply it:

- the list's "New" and Add buttons, which open the create form with the values
  filled in;
- dragging rows onto the list's sidebar entry;
- an action with `assign: <list>`, for example on a keyboard key.

```yaml
actions:
  move-today:
    label: "Today"
    key: "t"
    assign: today          # apply the assign of list `today`

lists:
  today:
    entity_type: todo
    condition: "entity.status == 'open' and entity.when == 'today'"
    assign:
      properties:
        when: today              # a literal
        start_date: { expr: "today()" }   # a value expression
      relations:
        in_area: AREA-home       # an entity id
```

A value is a literal, or `{expr: ...}` with a predicate value expression.
A literal is checked against the property's type at load: an integer, a
boolean, a decimal or a date in the property's format. `{expr: "nil"}` unsets
the property. The
expression has no entity, so `entity` and `related(...)` are not available;
`today()` and `now()` use the same clock as the list's condition. A relation
that allows one outgoing edge is replaced; any other relation gets the edge
added, so an assign never removes edges.

Use `relations: { has_owner: $user }` to link an item to the signed-in
user's entity. Set `user_entity_type` in `acl.yaml`. The user must be able
to read that entity. If the user has no matching readable entity, the
assign omits that relation and leaves any existing link alone. Other
assigned fields still apply. The normal relation write checks apply.

An entity page can also take an `assign`. A row dropped on a sidebar entry
generated from that page (`items_from: { page: ... }` or `entities:`) gets it,
and the relation value `target` names the entry's own entity:

```yaml
pages:
  project:
    entity_type: project
    assign:
      entity_type: todo          # the type of the items dropped here
      relations: { in_project: target }
```

An action with `assign:` is a key for the list's assign, so it takes no
`permission:`, `available_on` or `when`: the write is gated by the rows'
update permission, the same as a drop. Each item is written with the user's
own permissions, like an edit. A row the
user cannot update cannot be dragged, and a refused row is reported without
undoing the others. When an item still does not match the list's condition
after the write, a notice says so. Loading fails when an assign names an
unknown property or relation, a computed property, an enum value that does not
exist, or a relation that does not start at the item type.

### Quick entry (`ui.deck.quick_entry`)

`ui.deck.quick_entry` lets users create items from anywhere with one line of
text. Name one or more targets. Each target is a create form with a prefix:

```yaml
ui:
  deck:
    quick_entry:
      targets:
        - prefix: task             # letters, digits, - and _; case does not count
          form: create_task_quick  # a create form
          list: inbox              # optional: the list whose assign fills the form
        - prefix: idea
          form: create_idea_quick
      shortcut: CmdOrCtrl+Shift+Space   # optional, desktop app only
```

A project with one target can also put `form:` and `list:` directly under
`quick_entry:`, without `targets:`. That target has no prefix, so use `q`,
`/quick` or its "New" entry.

- In the command palette (`Cmd+K` or `Ctrl+K`), `task: buy milk` and Enter
  create a task named "buy milk". Shift+Enter opens the filled form instead.
- Press `q`, or open `/quick`, to start directly in create mode. `q` does
  nothing while a text field has the focus or a dialog is open. Text without a
  prefix goes to the first target the user may create. The arrow keys choose
  another.
- In the desktop app, the shortcut works even when another application is in
  front. It opens a small window on the active project, in create mode, for all
  targets. The window closes after a save, unless there is a warning to read.
  Pressing the shortcut again brings an open window to the front. When you
  switch projects, the shortcut moves to the new project and an open window
  closes.

The text goes to the title property of the type, or else to the first plain text
field of the form. Enter opens the form instead of saving when:

- no text was typed;
- a required field is still empty, or the user must type the id;
- the defaults cannot be loaded, or a relation default gives nothing;
- the server refuses the item.

A user without an entity is the exception to a default that gives nothing. The
item is then saved with that relation empty, and a message names the field.

A target is not shown when the user may not create its type, or when the
workspace is read-only.

The palette also offers a "New" entry per target, which opens the form. While
the user types, it finds matching lists and pages from their sidebar, and the
`toolbar_actions` of those lists that they may run.

Loading fails when `targets:` is empty or stands next to `form:` or `list:`,
when a prefix is missing, invalid or used twice, or when a form or list does not
exist.

When `list:` is set, the form is filled in with that list's `assign`, so a new
item lands in the list. The list must have an `assign` block and the same
entity type as the form.

The shortcut is a set of modifiers and one key joined with `+`. Modifiers are
`CmdOrCtrl`, `Cmd`, `Command`, `Ctrl`, `Alt`, `Option`, `OptionOrAlt`,
`Shift` and `Super`. At least one modifier is required. The key is a letter, a digit,
`F1` to `F12` or `Space`. The shortcut works in every application, so a
letter, a digit or `Space` also needs `Shift` or `Alt`. That keeps keys such
as `Cmd+V` free. Without `shortcut:` the desktop app uses
`CmdOrCtrl+Shift+Space`. When another application already holds the shortcut,
the desktop app logs a warning and `q` still works. A changed shortcut takes
effect when the project is opened again.

While `ui.deck.quick_entry` is set, no action may use `key: q`; loading fails
if one does.

The form is saved with your own permissions, like any create form.

### Buttons on a list (`toolbar_actions`)

`toolbar_actions` on a list shows actions as buttons in the list's header, next to the "New"
button. Use it for an action that does not work on a selected row, such as one that creates a
new entity from a script:

```yaml
actions:
  vvt-nieuw:
    label: "Nieuwe VvT"
    script: periodiek/vvt_nieuw.lua
    permission: "documenten:genereren"
    confirm: "Een nieuwe VvT aanmaken?"

lists:
  all_documenten:
    entity_type: document
    title: "Documenten"
    columns:
      - property: title
        link: detail
    toolbar_actions: [vvt-nieuw]
```

A list button runs the action exactly as a [navigation entry](#using-actions-in-navigation)
does. The script gets no `entity`. If the script returns a `redirect`, the UI navigates there.
If it returns a `message`, a toast is shown. Otherwise the list reloads, so a new entity the
script created appears. Unlike the sidebar, a list button asks for confirmation when the action
has `confirm`.

A button appears only for users who hold the action's `permission:`. This decides where the
button appears; it is not the access control. `POST /api/v1/_action/<id>` checks the permission
again on every run, and the script's writes are checked against the user's own ACL. With no
`acl.yaml`, or under `--read-only`, every user holds every permission, so the button is shown to
everyone.

Each ID in `toolbar_actions` must name an action that:

- exists;
- has a `script` (a `set` action has no row to change);
- has no `available_on` (an action with `available_on` runs only against an entity on its detail
  page);
- has a `label`, which is the button text.

An unknown ID, an action that breaks one of these rules, or an ID listed twice is a config error.
`key` is not used: a list button has no keyboard shortcut.

The same action may appear in `toolbar_actions`, in navigation and in `piles.actions`.

### Actions on the detail page

`available_on` offers a script action as a button on an entity's detail page.
The script runs against that entity, as the user who clicked, so its writes are
checked against that user's ACL and recorded under their name in the audit log.
A [command](#commands) cannot do this: it runs a shell process that does not
know who started it.

A typical case is a document generated from the graph and reviewed before it is
approved. The type has a `concept` and an `approved` face, and several document
kinds share it:

```yaml
actions:
  regenerate-soa:
    label: "Regenerate"
    script: regenerate-soa.lua
    available_on:
      entity_types: [document]
      faces: [concept]
    when: "entity.kind == 'soa'"
    permission: documents:regenerate
    confirm: "The concept will be overwritten with current data. Continue?"
```

```lua
-- actions/regenerate-soa.lua
local body = { "# Statement of applicability", "" }
for _, c in ipairs(rela.list_entities("control")) do
    table.insert(body, "- " .. c.id .. ": " .. (c.properties.title or ""))
end
-- entity.face is the face the page shows; write back to that same face.
-- It is "" on a type without faces, where the bare id is the address.
local address = entity.id
if entity.face ~= "" then address = address .. "@" .. entity.face end
rela.update_entity(address, {}, table.concat(body, "\n"))
return { message = "Regenerated" }
```

The button appears only when all of these hold:

- **`available_on.entity_types`** lists the entity's type. Without
  `available_on`, the action appears on no detail page.
- **`available_on.faces`**, if given, lists the face the page shows. Omit it to
  offer the action on every face. Each face must be declared on every listed
  type; the server refuses to start otherwise.
- **`when`**, if given, holds for the entity. It uses the same predicate
  language as a list's [`condition:`](#conditions-condition). If it reads a
  property that `visible:` hides from the user, the action is not offered to
  them at all, so a test such as `entity.status ~= 'approved'` cannot pass on
  a value they cannot see. `related(...)` is not available here.
  `rela validate` refuses an expression that does not compile.
- **`permission`**, if given, is held by the user. It is a global named
  permission from a role's `permissions:` list in `acl.yaml`, as on commands
  and documents. As there, the name is not checked against `acl.yaml` at
  load, and with no `acl.yaml` (or under `--read-only`) every user holds it.
  `rela acl audit` counts it as in use.

The server decides this, not the browser. It publishes each offered action in
the entity's `_actions` map as `action:<id>`, and checks the same rules again
when the action runs. A request for an entity that does not match is refused
before the script starts, so knowing an action's id does not let anyone run it
against another entity. `permission` is also enforced on every run of an
action without `available_on`, from a list, the sidebar or a next-action
offer. The IdP webhook is the exception: it runs its action as the webhook
receiver rather than as a user, so `permission` does not apply there, and it
refuses an action with `available_on`.

The check and the script run under the same write lock, so no other write in
the same server process can change the entity in between. If the
configuration was reloaded while the request waited for the lock, the request
is refused and the user can retry. With several `rela-server` processes on one
PostgreSQL database, a write from another process can still land between the
check and the script; the script's own writes remain limited by the user's
ACL.

The script receives the entity in the `entity` global, including `entity.face`.
After it finishes, the page shows the returned `message` and reloads the entity,
so the new content is visible at once. The panels below the entity (Changes,
documents, flow runs and "Mentioned by") are read again too, so the change the
script made shows in the Changes list without a page reload.

#### Order and style on the detail page

The detail page shows its action buttons after the commands, sorted by
`order:` and then by label. `order:` is a whole number, and lower numbers come
first. An action without `order:` counts as 0, so it comes before actions with
a positive number and after actions with a negative one. Without any `order:`,
the buttons are sorted by label, as before.

`style: danger` draws the button as a destructive action, in the same color as
Delete. Leave it out for the normal button. Any other value is a startup
error.

```yaml
actions:
  workspace-activate:
    label: "Make active"
    script: tenant-state.lua
    available_on: { entity_types: [tenant] }
    order: 10
  workspace-suspend:
    label: "Suspend"
    script: tenant-state.lua
    available_on: { entity_types: [tenant] }
    order: 20
  workspace-archive:
    label: "Archive"
    script: tenant-state.lua
    available_on: { entity_types: [tenant] }
    order: 90
    style: danger
```

Here the buttons read Make active, Suspend, Archive, with Archive in red.
`style:` and `order:` need `available_on`; on an action without it, they are
a startup error. The
"⋯" menu on a phone and in a narrow header uses the same order and color.
Both keys only change how the page draws the buttons. They do not change who
may run an action, and lists, boards and the sidebar ignore them. One
exception: when a `style: danger` action has `confirm:`, its confirm button
is drawn in the danger color wherever the action runs.
`/api/v1/_config` serves both keys with the action.

An action with `available_on` needs an entity, so it cannot be referenced from
a list's `actions`, a navigation entry, or a next-action offer. The server
refuses to start if one is. It is also not offered in edit forms: a script that
rewrites the body while a form is open would conflict with the form's autosave.

**Timeout.** Like every action, the script has 5 seconds. The action holds the
global write lock while it runs, so other writes wait. Keep regeneration within
that limit, for example by reading only what the document needs.

### Running actions from an MCP client

The remote MCP server (see [mcp-server.md](mcp-server.md#action-tools)) offers
two tools for actions. `list_actions` lists the actions the caller may run;
with an entity `id` it lists the actions the entity's detail page offers.
`run_action` runs one. It runs the same checks as
`POST /api/v1/_action/{id}`: `permission`, `available_on`, `when` and the read
gate on the entity. A refusal names the same error code as the HTTP answer.

An action with `confirm` runs only when the call passes `confirm: true`. Without
it, the tool returns the confirmation question, so the agent can ask the user
first. A request body (`request`) is accepted only by an action whose `request`
block sets `body: true`, within the same size limit. A script error shows the
script path, line, message and correlation id, never the source or captured
output.

### Lua Action Scripts

Action scripts live in the `actions/` directory at the project root. They have full access
to the rela Lua API (entity CRUD, graph queries, AI). A script can optionally return a table
to control the UI response.

#### Inputs available to the script

| Source        | Where           | Populated when                                                              |
| ------------- | --------------- | --------------------------------------------------------------------------- |
| Static config | `rela.params`   | Always — values from the action's `params:` map in `app.yaml`        |
| Selected row  | `entity` global | Only when invoked against an entity: from a list on a selected row (one call per entity), or from a detail page. The table has `id`, `type`, `face`, `properties`, `content`, `mod_time`, plus `prop(name, default)` and `strip_prefix()` methods |

When invoked from a navigation sidebar button, no entity is selected — the
`entity` global is `nil`. Always nil-check it.

```lua
-- actions/validate-ticket.lua
-- Selected row from the list (nil for sidebar/nav invocations).
if entity == nil then
    return { message = "Select a ticket first", message_type = "warning" }
end

-- Static parameter from app.yaml — values are always strings.
local strict = rela.params.strict == "true"

-- ... perform validation against entity.id, entity.properties, ... ...

return {
    message = "Validation passed",
    message_type = "success",      -- "success", "info", "warning", or "error"
    redirect = "/list/all_tickets" -- optional: navigate after completion
}
```

Scripts have the default Lua execution timeout (30 seconds). Actions run
concurrently with each other and with every other write. Each write a script
makes is atomic on its own, but a sequence of writes is not: another request
can change an entity between two of the script's calls. Returning nothing (or
`nil`) produces a silent success response.

### Request-scoped actions

By default an action script sees no part of the HTTP request that triggered it:
the body carries `entity_id` and nothing else reaches the script, and the return
value is projected onto the SPA's `{redirect, message, message_type}` toast
vocabulary.

A `request:` block opts one action into seeing the **whole request**, and lets it
return an **arbitrary response**. This is the escape hatch for integrations the
declarative [webhook routes](webhooks.md) cannot express — an odd payload
shape, a response a third party needs in a specific form, logic that is not
find/create/append.

```yaml
actions:
  icinga-alert:
    script: icinga-alert.lua
    request:
      body: true                    # rela.request.body / .raw
      query: true                   # rela.request.query
      headers: [X-Event-Type]       # allowlist; rela.request.headers
      max_body_bytes: 262144        # optional; default 1 MiB, ceiling 8 MiB
```

Everything is **off by default**. An action with no `request:` block behaves
exactly as it did before, including the SPA response shape.

#### `rela.request`

Present only for a request-scoped action, so `if rela.request then` is the
script-side test. The table is read-only.

| Field                    | Type   | Present when                                      |
| ------------------------ | ------ | ------------------------------------------------- |
| `rela.request.method`    | string | always                                            |
| `rela.request.path`      | string | always                                            |
| `rela.request.content_type` | string | always                                         |
| `rela.request.raw`       | string | `body: true` — the body verbatim                  |
| `rela.request.body`      | table  | `body: true` **and** the body parsed as JSON      |
| `rela.request.query`     | table  | `query: true` — first value per key; `query._all[k]` is the full list |
| `rela.request.headers`   | table  | always (empty without `headers:`), keyed lowercase |

A body that does not parse as JSON leaves `rela.request.body` nil while
`rela.request.raw` still holds the bytes — a script that expects a text or
vendor payload reads `raw`. A body over the cap is refused with **413**; it is
never truncated.

**Headers are an allowlist, never pass-through.** Request headers carry session
cookies, bearer tokens and proxy-injected identity assertions. `Authorization`,
`Cookie`, `X-Forwarded-*`, `X-Auth-Request-*`, `X-Remote-*`, `X-Authentik-*`,
`X-Pomerium-*` and the deployment's own `-principal-header` are refused at config
load however you spell them — the same floor a declarative webhook gets.

#### Returning a response

A request-scoped script may return the rich shape instead of the SPA shape:

```lua
-- actions/icinga-alert.lua
local alert = rela.request.body
if alert == nil or alert.host == nil then
    return { status = 422, body = "expected a JSON body with host", content_type = "text/plain" }
end

-- ... find or create the incident, append the notification ...

return {
    status = 202,
    body = rela.json.encode({ status = "accepted", host = alert.host }),
    content_type = "application/json",
}
```

| Field          | Type   | Default                                                    |
| -------------- | ------ | ---------------------------------------------------------- |
| `status`       | number | `200` when a `body` is set. Must be 2xx, 4xx or 5xx        |
| `body`         | string | empty. Must be a **string** — encode tables yourself       |
| `content_type` | string | `text/plain; charset=utf-8`                                |

`content_type` is an **allowlist**: `application/json`, `text/plain`,
`text/csv`, `application/xml`, `text/xml`. `text/html` is deliberately not
allowed — a rendered page belongs in a [document](#documents). The response is
served with `X-Content-Type-Options: nosniff`, a `sandbox; default-src 'none'`
CSP and `Cache-Control: no-store`, because a script-controlled body is
attacker-influenceable output served same-origin with the SPA.

A return **cannot mix** the two vocabularies. `{message = ..., status = ...}` is
a contract error, not a precedence rule: the two are read by different consumers,
so honoring one and dropping the other would be a silent half-delivery.

**A script that fails always produces rela's error envelope**, whatever status
it might have been going to return — a run that raised produced no return value,
so it chose no status. A script that wants to answer 4xx or 5xx returns one
deliberately, as above.

#### What this does not change

- `entity_id` in the body still resolves through the read-side ACL gate. An id
  the caller may not read leaves the `entity` global nil and the action still
  runs, exactly as before; a `request:` block is not a second route to an entity.
- `capabilities:` is unaffected. A request-scoped action with no
  `capabilities:` block still gets no `http`, no `ai`, no secrets and no
  `write_file`.
- Producer **authentication** is not rela's job. The proxy in front (such as oauth2-proxy)
  terminates it and hands rela an ACL-bounded request.
- **Idempotency is the script's job.** rela offers no dedup key here. A producer
  that retries will invoke the script twice, and the quiet failure mode is a
  notification appended to an incident body twice — match on a stable field from
  the payload before appending.

### Elevated updates

An action can set a field that its callers may not set directly. For
example, users may submit a processing record through the `submit` action,
but they may not change its `status` in the form or through the API. Declare
which fields the action may update past the caller's access rules:

```yaml
actions:
  submit:
    label: Submit
    script: submit.lua
    permission: submit
    available_on:
      entity_types: [processing]
    allow_acl_bypass: write
    elevated_updates:
      processing: [status, submitted_on]
```

The script makes the update inside `rela.bypass_acl`:

The script checks that the caller may act on this entity, then makes the
update inside `rela.bypass_acl`:

```lua
-- actions/submit.lua
local p = entity.properties
if p.owner ~= rela.principal.user then
    return { message = "Only the owner can submit this record", message_type = "error" }
end
if p.status ~= "draft" then
    return { message = "Only a draft can be submitted", message_type = "error" }
end
if p.title == nil then
    return { message = "Add a title first", message_type = "error" }
end
rela.bypass_acl(function(admin)
    admin.update_entity(entity.id, { status = "submitted", submitted_on = rela.today })
end)
return { message = "Submitted", message_type = "success" }
```

The ownership and status checks are required, not optional. The caller
picks the entity, and the elevated update works on any row of a listed type
that the caller can read. See "Elevated data-entry actions" in the ACL
security guide.

`admin.update_entity(id, properties)` is the only method on `admin` in such
an action. It has these limits:

- It writes only the types and properties in `elevated_updates:`. Any other
  property, the entity body and external refs are refused, and nothing is
  written.
- The caller must be able to read the target. A row the caller cannot read is
  reported as `entity not found`, like a row that does not exist.
- A client ceiling still applies. A client that `client_baselines` or
  `scope_grants` forbids to update the type, such as a read-only app token,
  gets a 403 and a `denied-write` audit row.
- `unmatched_principal: reject` still applies. A verified identity with no
  user entity gets a 403 and a `denied-write` audit row, even when its
  asserted roles grant the action's `permission:`.
- A read-only instance (`--read-only`) refuses the update, as it refuses
  every other write.
- When the action runs on one entity (`available_on:`), an update of that
  entity fails if the entity changed after the action read it. Each
  elevated update moves that check to the row it wrote, so the script may
  update the entity twice. A normal `rela.update_entity` of the same entity
  before the elevated update makes the elevated update fail, so make the
  elevated update first.
- Transition rules and validation apply as on any update.
- A trigger on the same entity is part of the elevated update: a value
  its `set` output writes is stored with the update and is not checked
  against `elevated_updates:`. A trigger's `script` output the update
  starts runs with the caller's normal access, or as `run_as` for a
  background script, unless the trigger's script sets its own
  `allow_acl_bypass`. The action's elevation does not carry over to it. A trigger's `create` and `relate` outputs are not
  checked against the caller's role grants; only the refusal of managed
  types and relations still applies.
- A transition guard still checks the caller's permission. To keep a field
  that only the action may change out of the form and the API, restrict it
  with `acl.yaml` field rules, not with a transition guard.
- A refused transition does not name the stored or the requested value,
  because the caller may not be able to see the stored one.
- The audit log records an `acl-bypass` row and the update. Both name the
  caller and carry `triggered_by: action:<id>`.

Elevation skips one check: the row-level `update:` grant in `acl.yaml`.
`acl.yaml` field write rules (`fields:` for `update`) do not apply to a
data-entry action script at all, elevated or not. The ordinary
`rela.update_entity` in the same script still needs the caller's `update:`
grant, so only the update inside the closure is elevated.

The elevated update runs only for the `_action` endpoint and the MCP action
tools. The identity provider webhook refuses an action that declares
`allow_acl_bypass`.

These rules are checked when the configuration loads:

- `allow_acl_bypass` on an action must be `write`.
- It needs `script:`, `permission:` and a non-empty `elevated_updates:`.
- Every type in `elevated_updates:` must be declared by its own name, not an
  alias, and every property must be declared on that type.
- A property must be one an update can write: not computed, a rollup, a file
  or an external ref. A `unique:` property is refused, because the update
  would let the caller test whether a hidden entity holds a value.
- A type with faces is listed one face at a time, as `type@face`, for
  example `policy@draft: [status]`. A bare type key is refused for a type
  with faces, and a face is refused for a type without them.
- `elevated_updates:` without `allow_acl_bypass: write` is refused.

The script is trusted code: review it like the `acl.yaml` rules it bypasses.

### AI actions (`llm`)

An `llm:` action asks an AI model to propose changes to one entity. You
configure what the model reads, what it is asked, and what it may propose. You
do not write a script.

By default the action proposes and the user decides. It writes nothing. The
detail page shows the proposal in a dialog with a checkbox per change. The
user applies the changes they check, and those writes go through the ordinary
edit APIs. So the user's own ACL, validation and audit apply to them, as if
they had made the edit by hand. With `apply: auto` the action writes the
proposal itself, in the background; see [Applying without review](#applying-without-review-apply-auto).

```yaml
actions:
  triage:
    label: "Suggest triage"
    permission: tickets:triage
    available_on:
      entity_types: [ticket]
    llm:
      prompt: |
        Pick a priority for this ticket and the concepts it affects.
        Prefer fewer concepts over more.
      inputs:
        properties: [title, kind]
        content: { max_chars: 8000 }
        related:
          - { relation: implements, fields: [title] }
      outputs:
        set: [priority]
        relate:
          - relation: affects
            candidates: "entity.status ~= 'retired'"
            fields: [title, summary]
            limit: 100
            max: 3
```

**Prompt.** `prompt` is plain text, sent as written. It is not a template. The
entity's data goes to the model as a separate JSON document, so the prompt
never needs to quote it. A short fixed preamble tells the model to treat that
document as data, not as instructions.

**Inputs.** These are the data the model reads. Everything is read as the user
who runs the action, so a hidden entity is left out and a hidden property is
never sent.

| Field | Description |
| ----- | ----------- |
| `properties` | Properties of the entity to send. The current values of the `outputs.set` properties are sent too |
| `content` | Send the entity's body. `max_chars` caps it (default 8000, at most 100000); a longer body is cut and marked as cut |
| `related` | Related entities to send. Each entry names a `relation`, a `direction` (`outgoing`, the default, or `incoming`), the `fields` to send for each entity, and a `limit` (default 20, at most 50). The id, type and title are always sent |

**Outputs.** These are what the model may propose.

| Field | Description |
| ----- | ----------- |
| `set` | Properties of the entity the model may propose a value for. Computed, rollup, file and external-reference properties are refused |
| `relate` | Outgoing relations the model may propose. The model can only pick from the `candidates` list rela sends, never invent an id |
| `create` | New entities the model may propose, each related to the entity. See below |

Each `relate` entry takes these fields:

| Field | Description |
| ----- | ----------- |
| `relation` | The relation type. The entity's type must be one of its `from` types |
| `candidates` | A condition on the target entity, in the language of a list `condition:`. Empty sends every target the user may read. `related(...)` is refused |
| `fields` | Properties to send for each candidate |
| `limit` | How many candidates to send (default 100, at most 200). When more match, the list is cut and the model is told so. The `limit` of every `inputs.related` and `relate` entry of one action may add up to at most 400 |
| `max` | How many relations the model may propose (default 1, at most 20, and not more than the relation's `max_outgoing`) |

A candidate the entity already points at is sent, marked as already related,
and left out of the proposal. A candidate whose condition reads a property the
user cannot see is left out. When the relation has a `max_outgoing`, the
relations the entity already has count against it, so the model is never
asked for more than still fit.

Each `create` entry lets the model propose new entities of one type:

```yaml
      outputs:
        create:
          - type: task
            relation: has-task
            properties: [title, estimate]
            max: 5
```

| Field | Description |
| ----- | ----------- |
| `type` | The entity type to create. A type with faces is refused |
| `relation` | The relation that links each new entity to the entity the action runs on. A relation with a required property is refused |
| `direction` | `outgoing` (the default: from the entity to the new one) or `incoming` (from the new one to the entity) |
| `properties` | The properties the model fills on each new entity. At least one |
| `max` | How many entities the model may propose (default 1, at most 20, and not more than the relation's `max_outgoing` or `max_incoming`) |

The dialog lists each proposed entity with its values. An entity with a
free-text value starts unticked. Applying one creates the entity and then the
relation, as the user, so the user needs the create grant for the type.

**What the model must answer.** rela derives a JSON schema from the outputs and
the schema and asks the provider for an answer in that shape. An enum
property may only take its declared values, an integer must be in range, and a
relation may only name a candidate. rela checks the answer itself as well,
because not every provider enforces the schema, and applies the schema's
own value rules, such as a decimal's scale. An answer that breaks a rule is
refused with an error that names the property, and no change from it is
proposed.

**What the model reads.** Each property value is cut at 2000 characters, and
the record names the properties that were cut. When the user may write none of
the `set` properties and no candidate is readable, rela answers with an empty
proposal without calling the model.

**Who may run it.** `permission:` is required, because each run costs a call to
the AI provider. The proposal only covers what the user may change: a property
they cannot write and a relation they cannot create are left out of the schema.
When that leaves nothing, the action is refused before the model is called.
Without an `acl.yaml`, every user holds every permission, so `permission:`
admits everyone.

**Provider.** The action uses the AI provider in `.rela/ai.yaml`, the same one
`ai.chat` uses in a [Lua action script](#lua-action-scripts). A server can
set one provider for every project that has no `ai.yaml` of its own, with
`rela-server -ai-config /path/to/ai.yaml` (or `RELA_AI_CONFIG`). The file
is read once at startup, and the server refuses to start when it is missing
or invalid. Name the API key with `api_key_env`, or set `ai_api_key` in a
project's secrets. In tenant mode the server-wide file is withheld from
tenants, like the operator's own `.rela/ai.yaml`, unless
`-tenant-shared-host-config` is set. Without a provider the action answers
503 `ai_not_configured`. `model` and `max_tokens` override the
provider's defaults for this action. One call may take at most two minutes.

**Text from other people.** The model reads entity data that other users wrote.
Such text can carry instructions aimed at the model (prompt injection). rela
sends it as data and bounds what the answer can be, but a free-text value can
still say anything. The dialog therefore shows a proposed text value unticked;
the user ticks it after reading it. Only enum, number, boolean, date and
relation proposals, and values of a property with a list of allowed values,
start ticked. Every other value starts unticked, including a custom type that
only checks a pattern, such as an email address or a URL.

**Stale proposals.** The model may take a while to answer. Before applying, the
dialog reads the entity again. A property that changed in the meantime is not
saved, and the dialog says so. A proposal that arrives after the user has moved
to another entity is dropped.

**From an MCP client.** `run_action` returns the proposal as
`{proposal: {entity, set, relate, create}}`. Apply the changes you accept with
`update_entity`, `create_entity` and `create_relation`.

#### Queueing proposals (`apply: queue`)

Set `apply: queue` inside `llm:` to submit field changes (`outputs.set`),
links to existing records (`outputs.relate`) or linked new records
(`outputs.create`) for later review. The action returns a changeset ID and
leaves the live graph untouched. The default `apply: propose` still opens
the interactive review dialog.

The server checks the proposal store and the caller's queue capacity
before calling the provider. A linked record needs two operations in the
same changeset, one to create it and one to add the link. Both require
permission. Queued creation requires generated IDs and a single-record
action. A planning failure discards the entire submission, including
earlier field changes. Batch runs skip ineligible rows and report the number
skipped. An invalid reply for any included row fails the batch.

The caller can list their own submissions at
`GET /api/v1/_changesets/llm` and inspect operation metadata at
`GET /api/v1/_changesets/llm/{id}`. These routes omit property values.
This experimental queue stores proposals. It does not apply them automatically.
Submitted changes count against proposal limits until they expire.

#### Applying without review (`apply: auto`)

With `apply: auto`, a run writes the proposal itself:

```yaml
    llm:
      apply: auto
      prompt: "Pick a priority for this ticket."
      outputs:
        set: [priority]
```

The run happens in the background. The button answers at once with a message
that the changes are being made; reload the entity to see them. The
background run uses the same gates and the same model call as a proposing
run, as the user who started it. It then writes every proposed change
through the ordinary write path, so that user's ACL, validation and audit
apply. A property that changed while the model was answering is skipped, as
in the dialog. A run on the same entity by the same user that is still
queued absorbs a second click.

A background run needs a server that runs background jobs: `rela-server` or
the desktop app. Elsewhere the action answers 503 `background_unavailable`.
A request with no user to run as answers 403 `identity_required`.
A failed run is logged. A run that may succeed later, such as one that met a
provider outage, is retried a few times; a refused run is not.

Only an `apply: auto` action can run where no user reviews it:

- **On a list.** Name it in a list's `actions:` and it runs on every
  selected row, one background run per row. The action's `available_on` type
  must be the list's type.
- **In a flow.** A job step with `action:` runs it on the flow's subject, as
  the flow's `run_as`. The step succeeds when the run applied its changes,
  and a refused run fails the step without a retry.

**Risk.** Nobody reads an auto-applied value before it is saved. Text in the
entity or its neighbours that was written by someone else can steer the
model (prompt injection). The schema still bounds the answer: an enum takes
a declared value, a relation names a candidate. A free-text property or a
created entity's text can hold anything the model writes. Use `apply: auto`
for outputs whose values are bounded, such as enums and candidate relations,
or where the input is written by people you trust. Give `permission:` only to
users who may change those fields anyway.

In a flow the risk is larger. The run writes as `run_as`, which is often a
job identity with wider grants than the people who write the subject. Anyone
who can edit the text the prompt reads can then steer writes made with
`run_as`'s grants. Grant `run_as` only the writes the action's outputs make.

**Data that moves.** The model sees everything the action's inputs read, and
it can copy any of it into a property it sets or a record it creates. That
target may be readable by more people than the input was. Make each output
property and each created type no more widely readable than the action's
inputs. In a flow, the inputs are read with `run_as`'s grants, so `run_as`
should read no more than the people who can read the outputs.

A background run that fails is logged on the server. It does not notify the
user who started it. A run that is still queued for the same action, entity
and user takes the place of a new one.

Limits in this version: the action runs on one entity type without faces, and
it cannot set relation properties.

#### Running on several entities (`batch`)

A `batch:` block lets the action run on several entities in one request: the
rows selected in a list, or the cards on a kanban board. The model gets every
entity in one call and proposes changes for each.

```yaml
actions:
  triage:
    label: "Suggest priorities"
    permission: tickets:triage
    available_on:
      entity_types: [ticket]
    when: "entity.status == 'new'"
    llm:
      prompt: Pick a priority for each ticket.
      inputs:
        properties: [title, kind]
        content: { max_chars: 4000 }
      outputs:
        set: [priority]
      batch:
        max: 20

lists:
  open_tickets:
    entity_type: ticket
    columns:
      - property: title
    actions: [triage]

kanbans:
  board:
    entity_type: ticket
    column_property: status
    actions: [triage]
```

| Field | Description |
| ----- | ----------- |
| `max` | How many entities one run takes (default 20, at most 50). `max` times `inputs.content.max_chars` may be at most 200000 |

A batch action proposes property values only, so `inputs.related`,
`outputs.relate`, `outputs.create` and `apply: auto` are refused.

**Where it runs.** List it in a list's `actions:` to run it on the selected
rows, or in a kanban board's `actions:` to show it as a button in the board's
header. A board button runs on the cards in the columns that are open, after
the board's filters. Collapse columns or filter the board to run on fewer
cards. Both surfaces refuse to start when there are more entities than `max`.
Every entry must be a labelled batch action on the list's or board's entity
type; anything else is a config error. The button appears for users who hold
the action's `permission:`.

**Each entity is checked as on its detail page.** The server checks the
permission once, then each entity: the user must be able to read it, and it
must match `available_on` and `when`. An entity that fails, or on which the
user may write none of the `set` properties, is not sent. The dialog says how
many entities were not sent, but not which or why. When no entity is left,
the model is not called.

**Review.** The run writes nothing. The dialog lists the proposed changes per
entity, and every change starts unticked: all entities go to the model in one
request, so text in one entity can steer what the model proposes for another.
The user ticks single changes, or a whole entity, and applies them. Each
entity is saved with an ordinary edit, and a property that changed since the
proposal is not saved. An entity whose part of the answer breaks a rule is
listed with the reason; the other entities' proposals still stand.

**Answer size.** `max_tokens` caps the whole answer, which covers every entity
of the run. Set it for `max` entities, not for one; an answer that is cut off
fails the whole run.

**Time.** One batch call may take at most five minutes. A proxy in front of
`rela-server` must allow a request that long.

**On a detail page and over MCP**, a batch action still runs on one entity, as
any `llm:` action does. Over the API, send `{"entity_ids": [...]}` to
`POST /api/v1/_action/<id>`; the answer is
`{batch: {proposals, failed, skipped}}`.

### Reserved Keyboard Shortcuts

The following keys are reserved for built-in list navigation and cannot be used as action keys.
An action that declares one fails at startup. The message names the key, the action and the
lists or boards that offer it:

```text
actions: "archive" declares key "e" and offered by list "inbox", but "e" is a reserved
list shortcut (edit); pick a key other than j, k, o, e, n, h, l
```

| Key | Built-in Function |
| --- | ----------------- |
| `j` | Move selection down |
| `k` | Move selection up |
| `o` | Open selected entity |
| `e` | Edit selected entity |
| `n` | Create new entity |
| `h` | Previous page |
| `l` | Next page |

### Validation Rules

- Action IDs must match `^[a-z0-9_-]{1,64}$`
- `set` properties must exist in the entity type's schema
- `script` paths must end in `.lua` and be local paths (no `..` or absolute paths)
- Keys must be unique within a list (no two actions on the same list can share a key)
- `allow_acl_bypass` must be `write`, and needs `script`, `permission` and a non-empty `elevated_updates`
- `elevated_updates` types and properties must exist in the schema; see
  [Elevated updates](#elevated-updates) for the property kinds it refuses
- An `llm` action needs `permission`, a `prompt`, and `available_on` with exactly
  one entity type without faces; see [AI actions](#ai-actions-llm) for the
  rules on its inputs and outputs

## Piles

A pile is a private, named collection of entities. Use one to gather work you
want to come back to: tickets to review, risks to discuss in a meeting, or
search results to export. Each user keeps their own piles. Nobody else can
see them.

New items go to the top of a pile. Adding an item that is already there
does not add it again. In clients with a **Move** action, place one item
before or after another in your own pile. Its added date stays the same.
This affects only that pile. It leaves project priorities and everyone
else's piles unchanged. Declared piles keep their automatic order.

### Adding to a pile

You can add entities to a pile from three places:

- **A list.** Select rows and choose **Add to pile** in the bulk bar. Pick an
  existing pile or create a new one from the selection.
- **Search.** Choose **Add results to pile** to put the search results on a
  pile.
- **The entity page.** Use **Add to pile** on the page of a single entity.

An operator can hide these buttons with
[`list_buttons`](#list-and-search-buttons-list_buttons) and
[`header_buttons`](#entity-header-buttons-header_buttons).

A read-only workspace refuses every change to a pile, so it shows none of
these buttons, no pile toggles and no **Remove from pile** on an entity page.
The piles themselves can still be opened, but the pile page offers no rename,
delete or remove.

A pile holds one face of an entity. When you add from a page or a row that
shows a face, such as `POL-1@draft`, that face goes on the pile. An id alone
is refused for a type with faces, and the message lists the faces you can
pick from.

A pile has a name and an icon. Names are unique per user, and the comparison
ignores case.

### Working with a pile

Piles appear in the sidebar with a count of their items. The Piles group shows
once you have a pile, so make your first one with **Add to pile**. Open a pile
to see its items in pile order within each type. From there you can:

- tick items and remove them. **Undo** puts them back, at the top of the pile
  rather than where they were;
- run an action on every item, or on the ticked items (see the `piles:`
  block below);
- export the pile;
- rename it, delete it, or copy its ids.

**Step through** opens the first item. The entity page then shows the pile
name and your position, such as `Reading · 1 / 12`. Press P and N to move to
the previous and next item. Stepping opens the face that is on the pile.

### Configuring piles

Piles work without any configuration. The optional `piles:` block in
`app.yaml` chooses what the pile menu offers:

```yaml
actions:
  close-ticket:
    label: "Close"
    set:
      status: closed

piles:
  # Actions the pile menu offers. Each runs once per item.
  actions: [close-ticket]
  # Transforms a pile can be exported with. Leave this out to offer every
  # registered transform.
  export: [docx, pdf]
```

- `actions` lists ids from the top-level `actions:` block. An action must have
  a `label`, and it must not use `available_on`, because a pile can hold
  entities of any type. The action runs through the normal action and update
  paths, so it is authorized per item. The result reports how many items
  succeeded and how many failed.
- `export` lists names from the schema's `transforms:` registry.

Config validation rejects an unknown action, an action with `available_on` or
without a label, an unknown transform, and any unknown key inside the block.
It warns when a `set:` action changes a property that no entity type declares,
because that action would fail on every item.

### Declared piles

The schema can declare piles that every user has, such as Favorites and
Notifications (see Declared Piles in the schema guide). These piles differ
from the ones users make:

- They appear in the sidebar in a group of their own, above the Piles group,
  unless a `pile:` navigation entry places them elsewhere.
- They are locked. The pile menu has no rename or delete.
- They are not offered in **Add to pile**. A toggle on the entity page, or a
  trigger, fills them instead.

A pile with `read_state: true` works like an inbox:

- Its items are listed newest first, without grouping by type.
- Unread items are shown in bold, and the sidebar row counts them.
- Each item shows who caused it and why, for example "Bob completed a task".
  The name is the person's title. When you cannot read that person, no name is
  shown.
- Tick items and choose **Mark read**, or choose **Mark all read**.
- With `auto_read: on_open`, opening an entity marks it read on the pile.

#### Toggles

A toggle is a button next to the entity title that puts the entity on a
declared pile, or takes it off again. It is how users mark favorites:

```yaml
piles:
  toggles:
    - pile: favorites
      icon: star
      label: Favorites
    - pile: watching
      icon: flag
      entity_types: [ticket, risk]
```

| Field          | Required | Description                                                   |
| -------------- | -------- | ------------------------------------------------------------- |
| `pile`         | yes      | The key of a declared pile.                                   |
| `icon`         | no       | The button icon. Defaults to the pile's icon.                 |
| `icon_active`  | no       | The icon while the entity is on the pile. Defaults to `icon`. |
| `label`        | no       | The name in the button's label. Defaults to the pile's name.  |
| `entity_types` | no       | Show the button only on these types. Defaults to all types.   |

The button is pressed while the entity is on the pile. Config validation
rejects a toggle without `pile`, a pile the schema does not declare, a second
toggle for the same pile, an unknown entity type and an icon that is not a pile
icon. The pile icons are `layers`, `star`, `flag`, `bookmark`, `inbox`,
`folder`, `tag`, `heart`, `clock`, `target` and `bell`.

### Relation toggles

rela validates `relation_toggles` and exposes them through `_config`. Rela
Deck does not yet render these buttons. The following example describes
the intended behavior of a Follow button for watchers:

```yaml
relation_toggles:
  follow:
    relation: watched-by
    label: Follow
    label_active: Following
    icon: bell
    icon_active: bell-active
    entity_types: [task]
```

| Field          | Required | Description                                                                 |
| -------------- | -------- | --------------------------------------------------------------------------- |
| `relation`     | yes      | The relation, named from the entity's side. See below.                       |
| `label`        | yes      | The button label while you are not linked.                                   |
| `label_active` | no       | The label while you are linked. Defaults to `label`.                         |
| `icon`         | no       | The button icon. Any [icon name](#icon-names).                               |
| `icon_active`  | no       | The icon while you are linked. Defaults to `icon`.                           |
| `entity_types` | yes      | The types that show the button.                                              |

The relation is named from the entity's side. A stored relation such as
`watched-by`, from task to person, links the entity to you. An inverse name
such as `assignee-of`, of a relation stored from person to task, links you to
the entity. The other end is always your own person record: the
`user_entity_type` record that `acl.yaml` maps you to. Without such a record
the button is not shown.

The button is pressed while the entity has the relation with your person
record. Pressing it creates or deletes the relation through the normal
relation API, so the `acl.yaml` rules for writing that relation decide, as
for any other relation write. The button grants nothing. A user who may
write the relation may also link another person with it, for example in a
form.

A [trigger](flows.md#notifying-assignees-and-watchers) can then notify
everyone linked this way.

Config validation rejects a toggle without `label`, `relation` or
`entity_types`, a relation that is neither a relation nor an inverse name in
the schema, an entity type that cannot stand at the entity's end of the
relation, an unknown icon and an unknown key.

### Limits

- A user can have at most 50 piles. Creating a 51st is refused.
- A pile holds at most 500 items. When you add to a full personal pile,
  items drop off the bottom in the order you set. This removes them from
  the pile only. A declared pile drops read items first.
- A push by someone else follows stricter limits; see Privacy below.
- Renaming an entity keeps it on every pile under its new id. Deleting an
  entity removes it from every pile. Deleting one face removes only that face.

### Privacy

A pile belongs to its owner, and only the owner can read it. Another user who
asks for your pile gets the same "not found" answer as for a pile that does not
exist. Pile names are not written to the server logs.

A pile never shows more than you may read. Every time you open a pile, each
item is checked against your current access. An item you can no longer read
is left out of the list, the count, stepping and the export. It is not
removed: when your access returns, the item comes back. Removing an item gives
the same answer whether the item is hidden, deleted, or was never on the pile.

Piles need a user identity. When the server cannot tell who you are, the piles
interface is hidden and the API answers with 403.

Lua scripts, [triggers](flows.md#add_to_pile) (the `add_to_pile` output) and MCP tools can put
items on a pile. They may also put items on another user's pile, addressed by
name. Such a push can only add. It cannot read the other user's piles, and
the items are still checked against the owner's access when the owner reads
them.

A push by someone else never removes your items. On a full pile it adds only
what fits and drops the rest. It creates a new pile only while you have fewer
than 25 piles, so 25 of your 50 piles can only be filled by you. The server
logs each such push with the pushing user, you as the target and the number of
items. It does not log the pile name.

Someone else cannot push to your declared piles, such as Favorites. The one
exception is a trigger's [`notify`](flows.md#notify) output, which adds to a declared pile with read
state. There, a full pile drops your read items first, then the oldest.

One small signal remains. The 500-item limit counts every stored item,
including items you cannot currently read. So you may notice that an old item
stayed on a full pile longer than you expected. This never tells you which
items are hidden, or how many.

## Calendars

A calendar lays date-bearing entities out in a **month** or **week** grid, with
drag-to-reschedule writing a new date back to the entity.

```yaml
calendars:
  schedule:
    title: "Schedule"
    default_view: month          # month | week (default: month)
    week_start: monday           # monday | sunday (default: monday)
    sources:
      - entity_type: task
        where: ["status != done"]
        date: due_date
        summary: title
        color: blue
    event:                       # extra detail on each chip
      fields:
        - property: assignee
        - property: priority
        - relation: belongs-to
          label: "Project"
    edit_form: edit_task
    create_form: create_task
```

Without an `event:` block a chip shows the event's title alone. Adding fields
is usually worth it — a calendar of bare titles rarely answers the question the
reader opened it with.

Reach it from the sidebar with a `calendar:` navigation entry:

```yaml
navigation:
  - label: "Schedule"
    calendar: schedule
```

### Calendar fields

| Field | Type | Description |
| --- | --- | --- |
| `title` | string | Heading above the grid (default: the config key) |
| `header` | string | Markdown rendered above the grid |
| `footer` | string | Markdown rendered below the grid |
| `default_view` | string | `month` or `week` — the period shown on first load |
| `week_start` | string | `monday` or `sunday` |
| `sources` | list | Entity-to-event projections; at least one required |
| `event` | object | Extra fields shown on an event chip |
| `day_start` / `day_end` | string | `HH:MM` bounds of the week-view hour axis (defaults `08:00` / `20:00`) |
| `max_events_per_day` | int | Chips per month-view day cell before `+N more` (default 3) |
| `edit_form` | string | Form offered when editing from an event's preview |
| `create_form` | string | Form opened by the "New" button |
| `filter_controls` | list | Interactive filters in the Filters menu (property controls only; see below) |

### Search and filters

A calendar has the list's search box and Filters menu in its header. Both are
kept in the URL (`?q=`, `?filter[status]=open`), so a link shares them.

- The search box matches the event's source entity, as on a list, and narrows
  what each source reads.
- A filter applies to the sources whose entity type has that property. A source
  whose type lacks it is not narrowed.
- The reader's search and filters narrow the events. They never widen what
  `where:` and the visible period already select.
- `filter_controls` on a calendar take property controls only. A relation
  control is not offered.

A calendar has no Sort menu: an event sits on its date. Document views have no
toolbar either, because a document is one rendered entity and not a list.

### Source fields

| Field | Required | Description |
| --- | --- | --- |
| `entity_type` | yes | The entity type to project |
| `label` | no | Name shown in the source legend (default: the entity type) |
| `where` | no | Filter clauses, all ANDed. No OR — use a second source |
| `date` | yes | A `date`- or `datetime`-typed property placing the event. A `date` yields an all-day event, a `datetime` a timed one. Entities without a value are skipped |
| `end_date` | no | Property ending a multi-day event. Must be the **same kind** as `date` |
| `summary` | no | Property used as the event title (default: the type's display property) |
| `description` | no | Property shown in the event detail |
| `color` | no | A hue or alias from [Color names](#color-names) |
| `max_span` | no | Days to look back for events starting before the visible period (default 31). Only meaningful with `end_date` |

Several sources merge into one grid, so a calendar can mix `task` and `meeting`
entities, each mapped its own way. Multiple sources are also how you express
**OR**, since a single source's `where` clauses are ANDed.

### Event chips

By default a chip shows the event's title. `event.fields` adds more beneath it,
using the same shape as kanban card fields — a property, or a relation whose
target titles are shown:

```yaml
    event:
      fields:
        - property: status
        - property: assignee
        - relation: blocked-by
        - relation: owned-by
          direction: incoming
          label: "Owner"
```

Each field renders on its own line as `label: value`. The label comes from,
in order: the field's own `label:`, the **relation type's label** from
`schema.yaml` for a relation field, then the raw name. So
`- relation: belongs-to` renders "belongs to: Apollo" when the relation
declares `label: belongs to`.

Properties have no authored label in the schema, so `- property: assignee`
renders "assignee: Alex". The UI does not title-case identifiers — labels are
authored, never derived — so write `label: "Assignee"` if you want one.

`show_label: false` drops the label for a value that already names itself:

```yaml
    event:
      fields:
        - property: priority
          show_label: false     # the badge already reads "High"
        - property: assignee
          label: "Owner"        # two person fields need naming
        - property: reviewer
          label: "Reviewer"
```

Values render through the same widgets as list cells and kanban cards, so dates
read human-readably and enums render as badges. A field with no value is
omitted rather than showing an empty label.

**Kanban cards take the same `fields:` config** — including `show_label` and
derived labels — and render through the same component, so the two surfaces
cannot drift.

### Ordering within a day

Events in a day cell are ordered:

1. **All-day events first**, before any timed one.
2. **Then by start time**, earliest first.
3. **Then by entity id**, so two events at the same time keep a stable order
   rather than reshuffling between refreshes.

```text
  Update changelog        ← all-day
  Ship the release        ← all-day
  09:15  Early standup
  13:00  Design review    ← same time, ordered by id
  13:00  Lunch & learn
  18:30  Retro
```

Times are the event's start in your **display timezone** (Settings), which is
also the timezone that decides which day it falls on — so a chip's position
never disagrees with the time printed on it.

A multi-day event sorts by where it *started*, so on its later days it appears
above events that begin that morning. That matches how other calendar apps
render spans.

### Multi-day events

An event with an `end_date` is drawn once per day it covers, with an arrow at
the chip's edge saying how it continues:

| Marker | Meaning |
| --- | --- |
| `→` | The event starts on this day |
| `↔` | It runs through this day, having started earlier and continuing after |
| `←` | It ends on this day |

Without them, five consecutive identical chips read as five separate events
rather than one five-day event. An event whose real start falls before the
visible period still shows a continuation marker on the first visible day,
rather than appearing to begin there.

### Toggling sources

A calendar with more than one source shows a **legend** above the grid naming
each one in its colour. Clicking an entry hides that source's events; clicking
again brings them back.

Which sources are hidden is carried in the URL (`?hide=0,1`), so a filtered view
is shareable and survives a refresh, exactly as the period and view are. Hiding
filters what is already loaded rather than refetching — toggling is a
glance-level gesture and should feel like one.

A field naming a property that one source's entity type lacks is simply not
rendered for that source's events — sources are heterogeneous by design, so a
field only has to make sense for the types that have it. A field that matches
**no** source is a config error.

### Clicking an event

Clicking a chip opens a **preview** of the entity — the same detail rendering
the entity page uses, in a modal — rather than jumping straight into an edit
form. The usual sequence is "see more, then maybe edit", and a small chip is a
poor basis for deciding to change something.

The preview is a read surface: it shows the entity's properties and content
without the entity page's Edit / History / Delete toolbar. Its two actions are
**Edit** (opening the calendar's `edit_form`, when one is configured) and
**Open full page**, where the full toolbar lives. Escape or a click outside
closes it, returning you to the period you were looking at.

### Drag to reschedule

Dragging an event to another day patches its date property. Two things are
worth knowing:

- **Drag is day-granular.** It changes the day and preserves the time of day.
  Dropping a 09:00 meeting on the next day leaves it at 09:00 — including
  across a daylight-saving boundary, where the underlying instant shifts but
  the wall clock does not.
- **`end_date` moves with `date`.** Both shift by the same whole-day delta in a
  single write, so a three-day event stays three days long.
- **A multi-day event moves relative to the segment you grabbed.** Dragging the
  middle day of an 11–15 event one day right shifts it to 12–16, not "start
  moves to the drop day". Every day of the span highlights while you drag, so
  it is clear the whole event is coming with you.

A user without update permission on an entity cannot drag it.

### Timezones

A `date` property is a calendar date: `2026-03-01` is 1 March everywhere. A
`datetime` is an instant, so which day it occupies depends on the display
timezone set in Settings — `2026-03-01T00:30:00Z` sits on 1 March in UTC and on
28 February in New York. The grid, the event's printed time and a drag all use
that same display timezone, so they never disagree.

### Sharing a source list with a feed

`calendars:` and `feeds:` (see [Calendar feeds](#calendar-feeds)) use the same
source field names,
so a YAML anchor can declare a projection once and serve both an in-app
calendar and a subscribable ICS feed:

```yaml
_task_events: &task_events
  - entity_type: task
    where: ["status != done"]
    date: due_date
    summary: title

feeds:
  tasks:
    sources: *task_events
calendars:
  schedule:
    sources: *task_events
```

The anchor holder must start with an **underscore** (`_task_events`). Unknown
top-level keys are rejected so a config typo is loud, and the underscore is how
you say "this is an anchor, not a section" — YAML resolves anchors at parse
time, so the definition has to live somewhere in the document.

The two config blocks are otherwise independent: a calendar has no `alarm:` or
`rrule:` (export concerns), and a feed has no `event:` or `default_view:` (view
concerns). Extra keys on the other side are ignored, so an anchor carrying
`color:` still parses as a feed source. Keeping them separate means either can
change without the other having to follow.

### Validation

A calendar fails config load — rather than breaking on first use — when:

- a source names an unknown entity type, or a `date`/`summary`/`description`
  property the type does not have
- `date` or `end_date` is not `date`- or `datetime`-typed, or is a `list`
  property (an event needs one date, and a drag would not know which to move)
- `date` and `end_date` are different kinds (one all-day, one timed)
- `date` uses a custom `format:`. Drag writes the property back, and only the
  default `2006-01-02` layout is supported today
- `default_view`, `week_start`, or a `color` token is not a known value
- `day_start` is not before `day_end`
- `edit_form` or `create_form` names a form that does not exist
- an `event.fields` entry matches no source's entity type

### Limits

- Only **month** and **week** views exist today; day and year are not built.
- Recurrence is not expanded — an entity with an `rrule` property renders on its
  base date only. `rrule:` remains a feed-export concern.
- Dragging changes the day, not the time, and events cannot be resized.

## Gantts

A gantt lays entities out against a **continuous time axis**, nested by
containment relations — which work contains which other work, and how those
nested spans relate. It is the third member of the view family: kanban shows
*status* spatially, calendar shows *dates*, a gantt shows *structure over
time*.

```yaml
gantts:
  delivery:
    title: "Delivery plan"
    hierarchy: [contains, has-epic, has-ticket]   # traversed as ONE set
    sources:
      project: { start: planned_start, end: planned_end, committed: target_date }
      epic:    { start: start,         end: end }
      ticket:  { start: scheduled_start, end: due }
```

Reach it from the sidebar with a `gantt:` navigation entry:

```yaml
navigation:
  - label: "Delivery"
    gantt: delivery
```

### Recursive containment

The hierarchy is **not** a fixed set of levels. `hierarchy:` names relation
types traversed parent-to-child as one set, and a self-referential relation
(`contains: from: [project] to: [project]`) nests to unbounded depth — a
project may hold sub-projects holding sub-sub-projects.

Because depth is unbounded, it is **navigated rather than displayed**:
clicking a bar re-roots the chart on that entity and rescales the time axis to
its subtree, with breadcrumbs leading back out. The twisty beside a name
expands a subtree in place instead. `default_depth` picks how many levels are
open on first load; everything deeper stays one click away.

### Scrolling through time

Every day has the same width: 4px at the Quarter zoom, 12px at Month and
40px at Week. A plan longer than the screen scrolls sideways; a shorter one is
stretched to fill it. The tree column and the date axis stay in place while
you scroll, and a bar's name stays beside the tree column while the bar
scrolls past. A bar ends at the end of its end date, so a Monday-to-Friday
task covers five full days.

- **Now** scrolls today into the middle of the screen. The chart opens there
  too when the plan covers today. When today lies just outside the plan, the
  axis is extended to include it; when it is further away, **Now** is
  disabled.
- **‹** and **›** scroll one week, month or quarter, matching the zoom.
- Changing the zoom keeps the day at the left edge where it was.
- A plan spanning many years at a fine zoom is drawn with narrower days, and
  the chart is flagged **compressed**.

### Rescheduling by dragging

You can change an entity's own `start` and `end` on the chart.

- Drag the bar to move it. Both dates move by the same number of days.
- Drag the left or right edge to change only the start or only the end. The
  end cannot move before the start.
- A short press without moving still drills in.
- Press Escape during a drag to abandon it.

The handles appear after the pointer rests on a bar, or when its name gets
keyboard focus. At that moment the SPA reads the entity once. It shows the
handles only when you may update the entity, both date fields are readable
and writable for you, and both hold a value. A bar whose source maps only one
of the two dates cannot be dragged, and a rolled-up span is never a drag
target.

From the keyboard, Tab from the bar's name to its start, move and end
controls. The arrow keys move the chosen control one day, or a week with
Shift. Enter saves and Escape cancels. Moving between the controls of one bar
keeps the change, so you can adjust start and end and save both at once.

Each gesture saves one change through the normal update path, so access
rules, validation and the audit log apply. The save re-reads the entity first
and sends field preconditions. If someone else changed a date since the chart
loaded, or the save is refused, the chart shows a message and returns the bar
to the stored dates. A `datetime` keeps its time of day and its offset; only
the date part moves. Gantt nodes carry
`face` on the wire when the type has faces, so the save goes to the face the
chart shows.

### Planned versus rolled-up spans

Each source maps up to three date roles, all independently optional:

- `start` / `end` — the entity's **own declared window**
- `committed` — an externally promised deadline

An entity with no dates of its own still renders: its span is the **rolled-up
envelope** of its descendants, computed on the server. The two spans are kept
separate on purpose, because their disagreement is the point:

- a child starting before or ending after its parent's declared window renders
  as an **overrun** (a dotted amber region with the planned window drawn as an
  inset) — the plan disagreeing with itself
- a rolled span ending after the `committed` date renders as a **past-commit
  rule** (red diagonal stripes below the bar) — a broken external promise

The two textures differ deliberately — dots versus stripes survive
colour-blindness and greyscale where amber-versus-red alone would not.

### Gantt fields

| Field | Type | Description |
| --- | --- | --- |
| `title` | string | Heading above the chart (default: the config key) |
| `header` / `footer` | string | Markdown rendered above / below the chart |
| `hierarchy` | list | Relation types traversed parent-to-child; at least one required |
| `multi_parent` | string | `first` (default) or `error` — see below |
| `on_cycle` | string | `error` (default), `prune` or `mark` — see below |
| `default_depth` | int | Levels expanded on first load (default 2) |
| `max_depth` | int | Levels per **response**, measured from the response's root (default 10). Drilling re-roots the walk, so deeper levels stay reachable; beyond-cap levels still fold into their ancestor's rolled span |
| `max_nodes` | int | Nodes per response (default 2000); exceeding it flags the response as truncated |
| `sources` | map | Date-role mapping keyed by entity **type** |
| `tooltip` | object | Extra fields on the hover card — `fields:` of `- property:` entries with optional `label:`, shared shape with kanban cards. Property fields only: values come from the redacted entity, so field-level `visible:` policy holds; relation fields are refused at load (neighbor titles would bypass row-gating) |
| `filter_controls` | list | Interactive filters in the Filters menu (property controls only; see below) |

### Search, filters and sort

A gantt has the list's search box and Filters menu, and a Sort menu for its
rows. Search and filters go to the server with the read (`q`, `filter[...]`).
The state is in the URL, so a link shares it.

- The server applies them to the visible rows **before** the roll-up. A row
  that does not match is dropped and is in no ancestor's rolled span, so the
  bars never show dates from a row the reader filtered out or cannot see.
- A matching child of a dropped parent becomes a root row.
- A drilled root stays in the chart, whether or not it matches.
- `q` searches the id and the text properties of each row, not its body.
- A date range filter reads dates as a list does: a stored timestamp in a
  `date` property never matches it (see [URL Sync for Filters](#url-sync-for-filters)).
- A filter applies to the source types that have the property. `filter_controls`
  take property controls only; a relation control is not offered.
- A filter on a property no source type has is refused with `invalid_filter`.
- A filter on a property the reader may not see is refused with
  `property_not_visible`, and a hidden value never matches a search.

The Sort menu orders the siblings at every level by `title`, `start` or `end`
(`?sort=-start`). It runs in the browser on the rows the server returned, so
changing the sort does not read again or collapse the chart. Rows without a
date sort last in both directions. The date is the rolled span when there is
one, else the planned window.

### Source fields

| Field | Required | Description |
| --- | --- | --- |
| `start` / `end` | no | `date`- or `datetime`-typed properties carrying the entity's own window |
| `committed` | no | A date property holding a promised deadline |
| `where` | no | Filter clauses, all ANDed, restricting which entities join the tree |
| `label` | no | Property used as the bar label (default: the type's display property) |
| `color` | no | Palette token, as on calendar sources |

A type reached by traversal but absent from `sources:` still renders — title
only, its span purely rolled up from descendants.

### Multiple parents and cycles

The graph permits shapes a tree cannot show, so both get an explicit policy
rather than a silent default:

- `multi_parent: first` renders an entity with two parents exactly once, under
  the parent that sorts first — deterministic, and roll-ups above it stay
  honest. `error` refuses the request instead, for projects that intend a
  strict tree. There is deliberately no `duplicate`: rendering one entity
  under two ancestors double-counts every roll-up above it.

  The root view checks every entity. A drilled view checks only the entity
  you drilled into and its descendants. Each of them fails the check when it
  has more than one visible parent, even if a parent sits outside the drilled
  subtree. An entity with two parents elsewhere in the graph makes the root
  view fail, but not a drilled view that does not contain it.
- `on_cycle` says what happens when containment loops (A contains B contains
  A). `error` (the default) refuses the request; `prune` drops the looping
  component and renders the rest; `mark` renders it in place and flags it.

  Under `mark` the loop is broken at exactly one edge: the entity the loop
  closes back onto keeps its ordinary position under its first parent, and the
  single edge that returned to it is not drawn. That node carries `in_cycle`
  on the wire and a `↻` marker in the SPA, and the entity holding the cut edge
  reports `has_more_children` — so a withheld edge never reads as a leaf. No
  entity is drawn twice, and no roll-up counts one twice.

  Which policy is right depends on the schema. A loop is a data error in a
  project plan that intends a strict tree, so `error` fails loudly; it may be
  a legitimate mutual containment elsewhere, which is what `mark` is for. The
  marker is therefore worded neutrally: it reports that an edge is not shown,
  not that something is broken.

Both `error` policies evaluate against the **requesting principal's visible
subgraph** (hidden entities must not be reportable), so under ACL the same
gantt can refuse for one principal and render for another — if a report of
the error cannot be reproduced, check whether the offending entities are
hidden from you.

### Validation

Loading fails when:

- `hierarchy` is empty or names an unknown relation type
- a source key is not an entity type, or a date role names a property the type
  does not have, is not `date`/`datetime`-typed, or is a `list` property
- a `where` clause does not parse (dropping a filter would silently widen the
  view, so it refuses instead)
- `multi_parent` or `on_cycle` is not a known value — including
  `multi_parent: duplicate`, which is named in the error
- a `label` is omitted for a type with no display property
- a `filter_controls` entry resolves on no source type

### Limits

- The gantt is **read-only** today: no drag-to-reschedule (moving a parent
  under roll-up semantics is a cascade write across all descendants).
- Dependency arrows are not drawn — dependencies are a separate graph from
  containment and deserve their own view.
- Dates render at day granularity; `datetime` values are treated as their date.

## Sankeys

A sankey draws **how entities of several types connect**, in columns from left
to right. Each entity is a node, and each relation between two nodes is a
ribbon. The width of a node follows the number of ribbons it carries. Use it to
see where work, cost or responsibility flows, for example labels to tickets to
categories.

```yaml
sankeys:
  flow:
    title: "Ticket flow"
    columns: [[label], [ticket], [category]]
    edges: [tagged, belongs-to]
    types:
      ticket:
        where: ["status != 'closed'"]
        color_by: priority
      label: { order: id }
```

Reach it from the sidebar with a `sankey:` navigation entry:

```yaml
navigation:
  - label: "Ticket flow"
    sankey: flow
```

### How it is drawn

- `columns` lists the entity types of each column. Types that share a column
  stack in the listed order, each under its own heading.
- A relation in `edges` is drawn when both ends are in the diagram, whichever
  way it points. The ribbon always runs from the lower column to the higher
  one. A relation between two entities in the same column is not drawn.
- Node order comes from a crossing minimiser, so ribbons cross as little as
  possible. Set `order:` on a type to pin its nodes instead.
- Hovering a node or ribbon dims everything it is not connected to.
- Clicking a node opens the entity in a detail panel over the diagram, and
  puts its id in `?selected=` so a reload or a shared link reopens it. The
  panel's expand control goes to the entity's own page, and its close control
  drops the selection.

### Pips

`pips:` on a type draws the entities related to each node as small dots on the
node's label line, for example the evidence of a control. A dot is not a
diagram node: it has no ribbon and does not count against `max_nodes`.
Clicking a dot opens that entity in the same detail panel.

```yaml
sankeys:
  coverage:
    columns: [[control], [clause]]
    edges: [covers]
    types:
      control:
        pips: { relation: evidenced-by, type: evidence, color_by: status, max: 6 }
```

The relation may point either way between the node and the pip type. Dots are
ordered by id. When a node has more than `max` of them, the rest show as `+n`.
The server reads all pips of a type in two batched reads, one of the pip type
and one of the relation, so the cost does not grow with the number of nodes.

Pips follow the same access rules as nodes. The pip type is row-gated and
redacted before a title or tone is read, and the `+n` count only includes
entities the principal may read. A principal who may not read the pip type
sees no dots and no count.

### Access control

The server reads the nodes through the same row gate and field redaction as a
list. It then applies `where:` to the redacted entities and applies the
`max_nodes` cap. A ribbon is kept only when both ends are visible. The answer
differs per principal, so it is never shared between users.

### Sankey fields

| Field | Type | Description |
| --- | --- | --- |
| `title` | string | Heading above the diagram (default: the config key) |
| `header` / `footer` | string | Markdown rendered above / below the diagram |
| `columns` | list of lists | Entity types per column, left to right; at least two columns, each type once |
| `edges` | list | Relation types drawn as ribbons; at least one |
| `max_nodes` | int | Nodes per response (default 2000); exceeding it flags the response as truncated |
| `types` | map | Per-type options, keyed by an entity type in `columns` |

Per-type options:

| Field | Type | Description |
| --- | --- | --- |
| `where` | list | Filter clauses, ANDed, evaluated on the redacted entity |
| `label` | string | Property used as the node label (default: the display property) |
| `order` | string | Property that pins the node order, compared as text then by id; `id` orders by id |
| `color` | string | A hue or alias from [Color names](#color-names) |
| `color_by` | string | Property whose value picks the tone; equal values share a tone |
| `pips` | object | Related entities drawn as dots beside each node, see below |

Pip options:

| Field | Type | Description |
| --- | --- | --- |
| `relation` | string | Relation type linking a node to its pips, in either direction. Required |
| `type` | string | Entity type of the pips. Required; must differ from the node's type |
| `label` | string | Property shown on hover (default: the display property) |
| `color_by` | string | Property of the pip type whose value picks the dot's tone |
| `max` | int | Dots per node (default 8, at most 50) |

### Limits

- The diagram is read-only.
- Node height follows the ribbon count; a weight from a property is not
  supported yet.
- The page does not refresh by itself when the data changes; reload it.

## Grids

A grid is a spreadsheet-style editor for a
[mutable record type](records.md#changing-rows), such as hours. It shows one
week, a column per day, with totals per row and per day. Each cell sums one
numeric field of the rows behind it.

```yaml
grids:
  my_week:
    title: "My week"
    records: hours       # a record type with mutable: true
    value: hours         # an integer or decimal field of that type
    owners: people       # a list of the record type's owner entities
    row_field: project   # optional
navigation:
  - label: "My week"
    grid: my_week
```

The grid has two layouts:

- Without `row_field`, it has a row per owner in the `owners` list.
- With `row_field`, it shows one owner at a time, picked above the grid, and a
  row per value of that field. For an enum field the rows are its values. For
  a string field the rows are the values already used that week, and
  **Add row** adds one.

### Entering values

- Type a number in a cell. A comma works as the decimal mark.
- Enter, Tab and the arrow keys move between cells and save the cell you
  leave. Escape drops what you typed.
- Paste a block copied from a spreadsheet; it fills the cells from the one
  you paste into, rightwards and down. Cells outside the grid are skipped.
- Typing in an empty cell appends a row. Changing a cell changes its one row.
  Clearing a cell, or typing 0, deletes its row.
- A cell with more than one row is read-only, because one number cannot say
  which row to change. Change those rows on the owner's page.

Each save goes through the same checks as any other change to a record row.
You need to be able to change the owner, and the record type's
`permissions:` apply.

### When someone else changed a cell

Each row carries a revision. When someone else changed or deleted a row after
you loaded the week, your save is refused. Before it fills an empty cell, the
grid also reads that cell again; if someone has filled it in the meantime, it
does not add a second row. In both cases the grid shows the other value under
the cell and keeps what you typed. Press Enter to save your value over theirs,
or Escape to keep theirs. Leaving the cell in any other way, by clicking
elsewhere, Tab or an arrow key, saves nothing; the cell stays in conflict until
you choose.

The grid does not refresh by itself when someone else changes the data;
reload the page to see their changes.

### Grid fields

| Field | Type | Description |
| --- | --- | --- |
| `title` | string | Heading above the grid (default: the config key) |
| `records` | string | A record type with `mutable: true`. Required |
| `value` | string | An integer or decimal field of the record type; each cell sums it. Required |
| `owners` | string | A list whose entity type owns the record type. Required |
| `row_field` | string | A string or enum field of the record type; see above |

The configuration is checked when it loads. These are errors: an unknown
record type, list or field; a record type that is not mutable; an owners list
of another entity type; and a required field other than `value`, since a cell
could not fill it. A required `row_field` is an error too, because a cell in
the row for no value could not be saved.

### Limits

- Days are UTC dates. A row belongs to the day of its timestamp in UTC.
- Without `row_field`, the grid shows 100 owners at a time, with buttons to
  page through the rest.
- A week reads at most 5,000 rows. When it has more, the grid shows a warning
  and is read-only, because a cell might hide rows it did not load.
- Owners you cannot read are left out.

## Commands

Commands let you define shell scripts in `app.yaml` that users can trigger from the UI.
Each command receives context-specific JSON on stdin and streams results back to the browser
as toast notifications using the `::rela::` line protocol.

### Configuration

Define commands under the `commands:` key:

```yaml
commands:
  export-json:
    label: "Export JSON"
    script: |
      echo '::rela::{"type":"message","text":"Exporting..."}'
      jq '.' > /tmp/export.json
      echo '::rela::{"type":"file","path":"/tmp/export.json","label":"JSON Export","action":"reveal"}'
    context: entity
    available_on:
      entity_types: [ticket]
    confirm: "Export this entity?"
    env:
      FORMAT: json
```

| Field          | Type   | Description                                            |
| -------------- | ------ | ------------------------------------------------------ |
| `label`        | string | Button text shown in the UI (required)                 |
| `script`       | string | Shell script executed via `sh -c` (required)           |
| `context`      | string | Scope: `entity`, `list`, `view`, or `global` (required)|
| `available_on` | object | Restrict where the button appears (optional)           |
| `confirm`      | string | Confirmation prompt before execution (optional)        |
| `env`          | map    | Custom environment variables (optional)                |
| `auto_open`    | bool   | Inert; removed by `rela migrate` (see File Downloads)  |
| `permission`   | string | ACL permission required to run this command (optional) |

### Authorization

Commands run arbitrary shell, so who may execute them is governed by the ACL.
Authorization is **bimodal** — it depends on whether the project has an
`acl.yaml` at all:

| Project state | Command with `permission:` | Command without `permission:` |
| ------------- | -------------------------- | ----------------------------- |
| No `acl.yaml` | runs | runs |
| `acl.yaml` present | runs only if the principal holds it | **denied** |
| `--read-only` | **denied** | **denied** |

In other words: with no policy configured nothing changes, and once you write a
policy every command must be granted explicitly. Grant via a role's
`permissions:` list, exactly like `history:read`:

```yaml
# app.yaml
commands:
  nightly-export:
    label: "Nightly export"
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

Commands the current user may not run are omitted from the API response, so
their buttons never render. That is a convenience, not the boundary — the
server re-authorizes every execution and returns 403 regardless of what the UI
showed.

> **`available_on` is not an authorization boundary.** It controls where a
> button *appears*; it is not checked at execution time, so a command scoped to
> one list or entity type can still be invoked directly against any other. Use
> `permission:` to control *who* may run a command, and note that a command
> reads whatever its context assembles from the caller-supplied `entity_id` /
> `list_id` — not from the page the button was on. See
> [what a command permission confers](acl-security.md#what-a-command-permission-actually-confers).
>
> **Adding your first `acl.yaml` is a breaking change for commands.** Every
> command needs a `permission:` and a matching grant, or it stops working. The
> failure mode is deliberate: a denied command is safer than an ungoverned one.

**`context: view` cannot be granted per-command yet.** View commands run
unchanged when no `acl.yaml` is configured, but are denied outright once one
is — setting `permission:` on them has no effect and produces a config warning.
A view command's stdin payload is the entire view traversal (every entity the
view reaches plus the relations between them), so a grant would confer read
access far wider than the entry entity, in a way that is not evident from the
config. Per-command view grants are deferred until that scoping is resolved.

### Context Scopes

Each command runs in one of four scopes, which determines the JSON it receives on stdin:

**`entity`** — runs from entity detail and view pages. Receives the entity with all properties,
content, and relations.

**`list`** — runs from list pages. Receives every entity of the list's type that the user may
read, after the list's `filters:`. The list's query scope and page scope are not applied, so the
script can receive more entities than the list shows. See
[What a command permission actually confers](acl-security.md#what-a-command-permission-actually-confers).

**`view`** — runs from view pages only. Receives the entry entity, all traversed collections,
and relations between them.

**`global`** — runs from the dashboard. Receives only project metadata.

#### Redacted and inaccessible properties

Entities on stdin pass the same ACL filtering as the page: the row gate and
field redaction. A property hidden from the current user by a `visible:` rule
is **absent from `properties`**. Absence alone is ambiguous — the property may simply never have
been set — so the payload names the withheld ones:

```json
{
  "context": "entity",
  "entity": {
    "id": "P-1",
    "type": "person",
    "properties": {"name": "Ann"},
    "redacted": ["salary"],
    "inaccessible": [{"name": "content", "reason": "git-crypt"}]
  }
}
```

- `redacted` — property names withheld by field-level ACL. Names only; the
  values are not in the payload. Absent or empty when nothing was redacted.
- `inaccessible` — fields whose stored bytes are unreadable (git-crypt
  encrypted with no local key). Distinct from `redacted`: the data is
  unavailable to *everyone* here, not just this user.

A command that writes entities back should treat both as read-only signals and
must not echo them into a write — doing so would erase the hidden values.

### Visibility Rules (`available_on`)

Without `available_on`, a command appears on every page that matches its context. Add
`available_on` to restrict it:

```yaml
available_on:
  views: [ticket_report]      # Only on specific views
  lists: [all_tickets]         # Only on specific lists
  entity_types: [ticket]       # Only for specific entity types
  dashboard: true              # Only on the default dashboard (global context)
                               # or a name: only on that named dashboard
```

A command appears if **any** condition matches.

### Environment Variables

Commands always receive:

| Variable            | Description                              |
| ------------------- | ---------------------------------------- |
| `RELA_PROJECT_ROOT` | Absolute path to the project root        |
| `RELA_CONTEXT`      | Context type (`entity`/`list`/`view`/`global`) |

Context-specific variables:

| Variable            | Available In         | Description              |
| ------------------- | -------------------- | ------------------------ |
| `RELA_ENTITY_ID`    | entity, view         | Current entity ID, always bare |
| `RELA_ENTITY_TYPE`  | entity, view         | Current entity type      |
| `RELA_ENTITY_FACE`  | entity, view         | Face on screen, empty for a faceless type |
| `RELA_ENTITY_REF`   | entity, view         | Address: `ID@face`, or the bare ID when there is no face |
| `RELA_LIST_ID`      | list                 | Current list ID          |
| `RELA_VIEW_ID`      | view                 | Current view ID          |

Custom variables from `env:` are added to the process environment.

On an entity type that declares [faces](content-states.md), a command runs
against the face the reader has on screen. `RELA_ENTITY_ID` stays bare, so a
script that predates faces keeps working unchanged; `RELA_ENTITY_REF` is the
address `rela update` and the HTTP API accept, so a face-aware script writes
back to the face it read:

```bash
rela update "$RELA_ENTITY_REF" --set reviewed_at="$(date -I)"
```

The payload an entity-context command receives is scoped to the invoking
principal: a row they may not read refuses with the ordinary not-found, a face
they may not read does the same, and a property hidden by `visible:` is absent
rather than raw. A command script therefore sees what its caller sees, never
more.

### The `::rela::` Line Protocol

Commands communicate results by writing lines to stdout with a `::rela::` prefix followed by
JSON. Lines without the prefix are treated as log output. A line over 64 KiB is
cut, ends in `[line cut]` and counts as log output. When a command fails, the
error shows the last 64 KiB of its stderr.

**Message types:**

| Type       | Purpose                          | Key Fields                            |
| ---------- | -------------------------------- | ------------------------------------- |
| `message`  | Toast notification               | `text`, `level` (info/warning/error)  |
| `error`    | Error toast                      | `text`                                |
| `file`     | Offer a file for download        | `path`, `label`                       |
| `entity`   | Entity update notification       | `id`, `entity_type`, `action` (created/updated/deleted) |
| `group`    | Start a collapsible group        | `label`                               |
| `endgroup` | End the current group            | —                                     |

**Example script:**

```bash
echo '::rela::{"type":"group","label":"Generated Files"}'
echo '::rela::{"type":"file","path":"out/report.pdf","label":"PDF Report"}'
echo '::rela::{"type":"file","path":"out/data.csv","label":"CSV Data"}'
echo '::rela::{"type":"endgroup"}'
echo '::rela::{"type":"message","text":"Done!","level":"info"}'
```

### File Downloads

A `file` message renders a **Download** button. Clicking it downloads the file
through the server to the browser that ran the command.

**The file must live inside the project root.** A relative `path` is resolved
against it; an absolute path outside it is refused. A refused file is still
listed, but without a download button — so write output somewhere under the
project directory (`out/` above), not to `/tmp`.

`label` is what the user sees and the name the file is saved as. It defaults to
the basename of `path`, and is cut at 4 KiB. One run gets a download button for
at most 1,000 files; later files are listed without one.

The server never sends the file's path to the browser. It sends an opaque
one-time token, and the download endpoint re-checks the command's
`permission:` against the current policy on every request. A token therefore
stops working when the permission is revoked or the server is restarted with
`--read-only`, and it expires 30 minutes after its command finishes.

> **Changed:** earlier versions ran an OS "open"/"reveal" launcher on the
> machine hosting the server, and `auto_open: true` fired it automatically.
> That only ever made sense for a desktop install — on a server it silently did
> nothing, and had it worked it would have opened the file on the server rather
> than for the user. Downloads replace both. The `auto_open` key is still
> accepted so existing configs keep loading, but it has no effect and is no
> longer sent to the browser. Run `rela migrate` to remove it from your
> `app.yaml`.

### Streaming and Cancellation

Command output streams in real time into stacked toast notifications. Long-running commands
can be cancelled by the user via a cancel button.

## User Defaults

The data entry app includes a **Settings** page where users can configure default values for
properties and relations. These defaults are applied automatically when creating new entities,
reducing repetitive data entry.

### Storage

User defaults are stored in `.rela/user-defaults.yaml` (gitignored, per-user). The file is
created automatically when a user saves settings for the first time.

```yaml
# .rela/user-defaults.yaml
defaults:
    assignee: alice
    priority: high
relations:
    belongs-to: backend
overrides:
    - entity_types:
        - ticket
      defaults:
          reporter: bob
      relations:
          tagged: bug
```

### Settings Page

The Settings page is accessible from the sidebar (gear icon at the bottom). It has three sections:

**Property Defaults** — Set default values for any property defined in the schema. The widget
type (text input, dropdown, date picker, etc.) matches the property's type. For enum/custom types,
a dropdown shows the allowed values.

**Relation Defaults** — Set a default target entity for any relation type. Choose the target
by searching its title or ID among the relation's target types. When creating a new entity, the
relation will be pre-filled with this target.

**Overrides** — Scope defaults to specific entity types. For example, set `priority: critical`
only when creating tickets, while leaving the global default as `medium`.

The page also lets you choose the interface language and turn on browser
notifications for the inbox (see [Inbox](#inbox)).

The defaults, the palette, the logo and the theme package are shared by every
user, so saving them needs the `settings:edit` permission when the project
has an `acl.yaml`, and a read-only workspace never saves them. A user who
cannot save them sees only their own preferences on the page: language,
notifications, display time zone and the application info. The page leaves
the rest out, with the file paths it is stored in. This tidies the page; it
hides nothing secret, and every save checks the permission itself. Hide the
Settings button with [`builtins.settings`](#built-in-sidebar-rows-builtins).

### Resolution Order

When creating a new entity, default values are resolved in this order (highest priority first):

1. **Entity-type override** from user defaults (e.g., ticket-specific override)
2. **Global user default** (e.g., `assignee: alice`)
3. **Form-level default** (from `app.yaml`, e.g., `default: medium`)
4. **Schema default** (from `schema.yaml` type definition)

User defaults never override values explicitly set by the user in the form.

## Complete Example

A ticket management system with forms, lists, views, dashboard, and grouped navigation:

```yaml
version: "1.0"

app:
  name: "Support Tickets"
  description: "Internal ticket management"

git:
  require_pr: [main]

styles:
  ticket_status:
    open: blue
    in-progress: purple
    resolved: green
    closed: gray
  priority:
    critical: red
    high: orange
    medium: yellow
    low: green

forms:
  create_ticket:
    entity_type: ticket
    title: "New Ticket"
    body: true
    fields:
      - property: title
        label: "Title"
        required: true
      - property: priority
        label: "Priority"
        default: medium
      - property: assignee
        label: "Assignee"
      - property: due_date
        label: "Due Date"
        widget: date
      - property: status
        hidden: true
        default: open
    relations:
      - relation: belongs-to
        direction: outgoing
        target_type: category
        label: "Category"
        widget: select

  edit_ticket:
    entity_type: ticket
    title: "Edit Ticket"
    mode: edit
    body: true
    fields:
      - property: title
        label: "Title"
      - property: status
        label: "Status"
        transitions:
          open: [in-progress, closed]
          in-progress: [open, resolved]
          resolved: [closed, in-progress]
          closed: [open]
      - property: priority
        label: "Priority"
      - property: assignee
        label: "Assignee"
      - property: due_date
        label: "Due Date"
        widget: date

  create_category:
    entity_type: category
    title: "New Category"
    fields:
      - property: name
        label: "Name"
        required: true

actions:
  resolve-ticket:
    label: "Resolve"
    key: "r"
    set:
      status: resolved
  close-ticket:
    label: "Close"
    key: "c"
    confirm: true
    set:
      status: closed

lists:
  all_tickets:
    entity_type: ticket
    title: "All Tickets"
    columns:
      - property: title
        label: "Title"
        sortable: true
        link: detail
      - property: status
        label: "Status"
        sortable: true
      - property: priority
        label: "Priority"
        sortable: true
      - property: assignee
        label: "Assignee"
      - property: due_date
        label: "Due"
        sortable: true
    sort:
      - property: priority
        direction: asc
    filter_controls:
      - property: status
        widget: multi-select
      - property: priority
        widget: select
    create_form: create_ticket
    edit_form: edit_ticket
    actions: [resolve-ticket, close-ticket]
    page_size: 25

  open_tickets:
    entity_type: ticket
    title: "Open Tickets"
    columns:
      - property: title
        link: detail
        sortable: true
      - property: priority
        sortable: true
      - property: assignee
    filters:
      - property: status
        operator: "="
        value: open
    create_form: create_ticket
    edit_form: edit_ticket
    page_size: 25

  my_tickets:
    entity_type: ticket
    title: "My Tickets"
    columns:
      - property: title
        link: detail
        sortable: true
      - property: status
        sortable: true
      - property: priority
        sortable: true
    filters:
      - property: assignee
        operator: "="
        value: $user
    create_form: create_ticket
    edit_form: edit_ticket
    page_size: 25

views:
  ticket_detail:
    title: "Ticket Detail"
    entry:
      type: ticket
    traverse:
      - from: entry
        follow: blocks
        collect_as: blocks
      - from: entry
        follow_incoming: blocks
        collect_as: blocked_by
    sections:
      - heading: "Ticket"
        source: entry
        display: properties
        fields:
          - property: status
          - property: priority
          - property: assignee
          - property: due_date
            label: "Due Date"
      - source: entry
        display: content
      - heading: "Blocks"
        source: blocks
        display: cards
        fields:
          - property: status
          - property: priority
        empty_message: "Not blocking any tickets"
      - heading: "Blocked By"
        source: blocked_by
        display: cards
        fields:
          - property: status
        empty_message: "Not blocked"

dashboard:
  title: "Dashboard"
  description: "Ticket overview"
  cards:
    - title: "Open Tickets"
      query: "type:ticket status:open"
      display: count
    - title: "By Status"
      query: "type:ticket"
      display: breakdown
      group_by: ticket_status
    - title: "Critical"
      query: "type:ticket prop:priority=critical"
      display: table
      columns:
        - property: title
          label: "Title"
          link: detail
        - property: assignee
          label: "Assignee"
      limit: 5

commands:
  generate-pdf:
    label: "Generate PDF"
    script: |
      PDF="out/ticket-${RELA_ENTITY_ID}.pdf"
      # ... generate PDF ...
      echo "::rela::{\"type\":\"file\",\"path\":\"$PDF\",\"label\":\"Ticket PDF\"}"
    context: entity
    available_on:
      entity_types: [ticket]

kanbans:
  ticket_board:
    entity_type: ticket
    title: "Ticket Board"
    column_property: ticket_status
    columns:
      - value: open
        label: "📥 To Do"
      - value: in-progress
        label: "🔧 In Progress"
      - value: resolved
        label: "✅ Done"
    card:
      title: title
      fields:
        - property: priority
        - property: assignee
    edit_form: edit_ticket
    create_form: create_ticket

navigation:
  - label: "Dashboard"
    dashboard: true
  - group: "Tickets"
    items:
      - label: "My Tickets"
        list: my_tickets
      - label: "Open Tickets"
        list: open_tickets
      - label: "All Tickets"
        list: all_tickets
      - label: "Ticket Board"
        kanban: ticket_board
```

## Analysis

The data entry app includes a built-in analysis page at `/analyze` that runs the same quality
checks as the CLI's `rela analyze all` command. It checks properties, cardinality constraints,
custom validations, orphans, duplicates, and ID gaps — displaying results grouped by category
with links to affected entities.

When a dashboard is configured, a validation summary card is automatically appended showing the
total error and warning counts with a link to the full analysis page.

In each issue row the entity title links to that entity, while the message is a
separate click target that reveals more about the failure. For a
`content.required-headers` validation, clicking the message expands a detail row
listing exactly which required headers the entity is missing (only exact-match
headers; regex `pattern:` checks are not listed). A validation whose Lua script
failed instead opens the script-error dialog from the same message click.

The page shows only what you may read. A property finding starts with the
field's `label` from the schema, or with its property name when it has none,
such as "Summary: This field is required". A field that `visible:` hides from
you is not checked, because you cannot see or fix it.

No configuration is needed — the analysis page is always available in the sidebar.

## Documents

Documents are read-only rendered markdown, produced either by a shell
`command:` that writes markdown to stdout or by a Lua `script:` that does the
same via the embedded runtime.

There are two kinds, distinguished by whether `entity_type:` is set:

| Kind | `entity_type:` | URL | Where it appears |
|------|----------------|-----|------------------|
| **Entity-anchored** | set | `/document/<name>/<entity_id>` | Panel on the entity's detail view |
| **Standalone** | omitted | `/document/<name>` | Sidebar, via a `document:` navigation entry |

Use an entity-anchored document for content *about one entity* (a release's
notes, a ticket's summary). Use a [standalone document](#standalone-documents)
for content that is company-wide — a periodic sales report aggregated across
many types — which would otherwise have to be anchored to an arbitrary entity
that does not actually drive its content.

Captured markdown is converted to HTML via goldmark. Links using app-relative
paths (e.g. `/form/<form_id>/<entity_id>`, `/entity/ticket/TKT-001`) get a
`return_to` query param appended automatically on form links so the user lands
back on the document after submitting the form. See "Links in rendered
documents" below.

Both kinds carry an **Export as ...** entry in the header's more menu (the
ellipsis button) when the schema registers any `transforms:`, converting the
document's markdown to PDF/DOCX/etc. Export is gated exactly like the render — same checks, same order — so a
document you may view is one you may export. Documents using a `command:` renderer are not
exportable. See [View Export & Transforms](transforms.md#exporting-a-document).

The entity page's documents panel shows every entity-anchored document whose
`entity_type` matches the current entity. SSE live-reload re-renders a document
when any entity changes (see the "SSE live-reload" caveat below).

An entity-anchored document is also reachable on its own page at
`/document/<name>/<entity_id>` (used by `rela.url.document` links and direct
deep-links). On that page the header shows Back and Refresh by default; add
an `edit:` block to the doc config to also expose an Edit button that takes
the user to a configured form, with a `return_to` query param so saving
returns to the document.

### YAML schema

```yaml
documents:
  release_notes:
    title: "Release Notes"         # shown as the panel title
    entity_type: release           # renderer runs only for this type
    script: docs/release_notes.lua # OR command: — exactly one must be set
    timeout: 15                    # seconds; defaults to 30
    edit:                          # optional; renders an Edit button on the
      form: edit_release           # full-page /document/... view
      label: "Edit release"
  ticket_summary:
    title: "Ticket Summary"
    entity_type: ticket
    command: ["my-renderer", "{in}"] # argv array; {in} = entity markdown file
    timeout: 30
  sales_review:                    # standalone — no entity_type
    title: "Verkooprapportage"
    script: docs/sales_review.lua
    permission: report:sales       # optional; see "Gating a document"
```

| Field         | Type   | Description                                                       |
| ------------- | ------ | ----------------------------------------------------------------- |
| `title`       | string | Display title                                                     |
| `entity_type` | string | Entity type this document is about. Omit for a standalone document |
| `command`     | string | Shell command producing markdown on stdout (exclusive with `script`) |
| `script`      | string | Lua script under `scripts/` (exclusive with `command`)            |
| `timeout`     | int    | Render timeout in seconds; defaults to 30                         |
| `permission`  | string | Global named permission required to render (optional; REQUIRED when `allow_acl_bypass` is set) |
| `allow_acl_bypass` | string | `read` — let the script read past the caller's ACL (optional; see "Elevated documents") |
| `edit`        | map    | Edit button config; entity-anchored documents only                |

Validation is strict: exactly one of `command:` or `script:` must be non-empty.
Configs with both, or with neither, are rejected at startup. For `script:`
docs, the referenced file is checked for existence at startup too, so typos
fail loudly instead of at the first HTTP request. When an `edit:` block is
present, both `form:` and `label:` are required and `form:` must reference a
known form ID. Note that a bare `edit:` line with no subkeys is treated as
"field absent" (no button, no validation error); to catch a stub block write
`edit: {}` instead so the required-field checks fire.

`entity_type:` is optional — omitting it declares a standalone document rather
than being an error. An `edit:` block on a standalone document is rejected,
since there is no entity for the button to open.

### Standalone documents

A document with no `entity_type:` renders company-wide content — typically a
report aggregated across many entity types — at `/document/<name>`, with no
entity id in the URL. Reach it from the sidebar with a `document:` navigation
entry:

```yaml
documents:
  sales_review:
    title: "Verkooprapportage"
    script: docs/sales_review.lua

navigation:
  - label: "Dashboard"
    dashboard: true
  - label: "Verkooprapportage"
    document: sales_review
```

Rules:

- **Script-only.** A `command:` renderer is handed the entry entity as its
  `{in}` file, and a standalone document has no entry entity, so `command:` is
  rejected rather than run against an empty or guessed one.
- **`rela.document.entry_id` is `nil`** (not `""`). Scripts should already
  tolerate this — list-render mode has behaved the same way since it shipped.
- **Only standalone documents can be navigation entries.** Pointing
  `document:` at an entity-anchored document is a config error: the sidebar has
  no entity id to put in the URL.
- **No disk caching.** Command renders cache on the entry entity's hash, and
  there is no entry entity here. Use `rela.cache.memoize` inside the script.
- **SSE live-reload re-renders on any entity change**, since the document
  declares no dependencies. Until `rela.document.depends_on` lands,
  the Refresh button is the reliable way to update a stale report.

### Gating a document

`permission:` restricts a document to principals holding a global named
permission granted through a role's `permissions:` list in `acl.yaml` — the
same mechanism behind `history:read` and the `delegate-*` family:

```yaml
# app.yaml
documents:
  sales_review:
    script: docs/sales_review.lua
    permission: report:sales

# acl.yaml
roles:
  directie:
    permissions: [report:sales]
```

A principal without the permission gets a **403** naming the document and the
required permission, and the renderer never runs.

The menu is **not** filtered: a `document:` navigation entry is shown to every
principal, and `/api/v1/_config` serves the document config in full. That is
deliberate and matches the rest of the app — see
[ACL security](acl-security.md#sidebar-menu-structure-is-principal-independent).
Your `app.yaml` is an operator-authored file that lives in your repo, so
document names, script paths, and permission names are not secrets; hiding them
from the API would buy nothing and make the menu differ per user for no gain.
A user may therefore see an entry that 403s, which is the accepted trade: an
actionable error beats a silently divergent menu.

What *is* protected is the entity data behind the document, by the read ACL —
that is the boundary, and it does not depend on `permission:` at all.

Note this differs from `commands:`, which **fails closed** under a configured
`acl.yaml`: a command without `permission:` is denied. Documents fail open
because their content is already bounded by the read ACL, while a command
shells out and its side effects are not. If you are adding both to the same
config, the identical-looking `permission:` key has opposite defaults.

`permission:` is **optional, and its absence is not an oversight.** Document
*content* is already bounded by the ACL: a document's Lua reads go through the
same gated reader as every other read path, so a principal who cannot read the
underlying entities renders an empty or partial report either way. It is not
the confidentiality boundary, so requiring it everywhere would be ceremony.

What it *does* buy on an ordinary document is honesty about scope. A report
titled "company-wide revenue" rendered for someone who can see a tenth of the
rows shows a smaller number that looks just as authoritative — nothing leaked,
but the page now asserts something untrue. Use `permission:` when a report
makes a claim its reader may not be able to compute, when the *composition* is
sensitive even though the parts are readable, or simply to keep reports a user
cannot act on out of their menu.

### Elevated documents (`allow_acl_bypass: read`)

Some reports must compute over rows the reader is not allowed to see. Consider
sales managers who each own a client set and cannot see the others — not just
the figures, but the clients' *existence*. A report benchmarking a manager
company-wide, or against the top performer, cannot be built from their own
view, and no `acl.yaml` role fixes it: granting enough to **compute** the
benchmark grants enough to **enumerate** the competitors.

`allow_acl_bypass: read` lets that document's script read past the caller's
ACL:

```yaml
documents:
  sales_benchmark:
    title: "Verkoop benchmark"
    script: docs/benchmark.lua
    allow_acl_bypass: read
    permission: report:sales
```

The script uses `rela.bypass_acl(fn)` for the reads that must span the graph;
everything outside that closure stays gated as usual. Elevated reads are
audited (`acl-bypass-read`).

**`permission:` is required here**, and this is the one case where it is the
confidentiality boundary rather than an intent gate — an elevated render has
nothing downstream bounding its output. A configured `acl.yaml` is required
too: with no policy the permission names a capability nothing can withhold, so
the document is refused rather than served to everyone.

**Only `read` is accepted.** A render is served on a `GET`, so `write` and
`read+write` are a config error: elevated writes there would not be idempotent
(browsers prefetch, users refresh, the SPA retries) and would foreclose caching
an otherwise principal-independent render. Put them in a trigger script or
a schedule instead.

Note what this rule does and does not do. A document script *can* already write
through the ordinary `rela.create_entity` / `update_entity` / `delete_entity`
bindings, bounded by your own permissions — refusing `write` here prevents a
render mutating **beyond** them, it does not make rendering read-only.

**The script is trusted code.** Nothing stops it printing the rows it read
instead of a statistic derived from them, so `permission: report:sales` really
grants "may read whatever this script reads". Review the `bypass_acl` block
before deploying, and treat the permission as equivalent to the read access the
script performs.

On an entity-anchored document `permission:` applies *in addition to* the
per-entity read gate — it narrows access, and can never widen it.

### External command renderer (`command:`)

`command:` is an **argument array**, executed directly. There is no shell, so
pipes, redirection, globbing, and variable expansion are not available — and no
quoting or escaping is needed. The program must write the rendered markdown to
stdout.

```yaml
command: ["my-renderer", "{in}"]
```

| Placeholder | Expands to |
|-------------|------------|
| `{in}`      | Path to a temp file holding the entry entity's markdown, frontmatter included |

The entity id is the `id:` key of that file's frontmatter, so a renderer that
needs it reads it from the file.

> **Migrating from `{id}` / `{id_lower}`**
>
> Those placeholders were removed. They spliced a request-derived value into a
> shell string, which made the entity id the one piece of user-controlled data
> reaching `sh -c` — an id beginning with `-` arrived as an option flag rather
> than an operand. A config still using them is **rejected at load** with an
> error naming `{in}`.
>
> Two other things changed with the shell:
>
> - **A string `command:` is no longer valid**; use an array.
>   `command: "my-renderer"` → `command: ["my-renderer"]`.
> - **The working directory is no longer the project root.** Name the program
>   on `PATH` or by absolute path rather than relying on a relative path such
>   as `render.sh`.
>
> - **A sandbox is now required.** Commands run confined via `internal/cmdexec`
>   (bubblewrap on Linux, `sandbox-exec` on macOS) and **fail closed**: on a host
>   with no mechanism available, the render is refused rather than run
>   unconfined. Previously `command:` ran through a bare `sh -c` with no
>   confinement.
>
>   On Linux, installing bubblewrap is necessary but **not always sufficient**:
>   bwrap also needs unprivileged user namespaces. Distributions that restrict
>   them (Ubuntu 23.10+ with `kernel.apparmor_restrict_unprivileged_userns=1`,
>   or `kernel.unprivileged_userns_clone=0`) will refuse renders even with
>   bubblewrap installed. The server logs the specific reason at startup under
>   `external command confinement`.
>
> Shell features (pipes, redirection) are unavailable by design. If you need
> them, put them in a script file and invoke that script as the program.

Command renderer output is cached to disk at
`.rela/documents/<entry>-<document>-<hash>.html`, keyed by the document and
an FNV hash of the entry entity, with the Markdown it was made from beside it
in a `.md` file. Subsequent requests for the same document and entity skip
the command and serve the cached HTML (or, with `format=markdown`, the
Markdown) until the entity changes.

### Lua script renderer (`script:`)

The `script:` field is a path under the project's `scripts/` directory
(e.g. `docs/release_notes.lua`). The script runs with a writer runtime —
it can read the full graph, call `ai.chat`, and use `rela.cache.memoize` —
but anything it writes to stdout (via `print()`) is captured as the
document's markdown.

When invoked in document mode, the runtime exposes extra context:

| Variable                   | Meaning |
|----------------------------|---------|
| `rela.mode`                | Always `"document"` in this context; `nil` elsewhere |
| `rela.document.id`         | The key under `documents:` in `app.yaml` |
| `rela.document.entry_id`   | The address of the entity being rendered: its ID, or `ID@face` for a type that declares faces; **`nil` for a standalone document** |

A script shared between both document kinds should branch on `entry_id`
rather than assume it:

```lua
if rela.document.entry_id then
  -- entity-anchored render
else
  -- standalone render: aggregate across the graph
end
```

`entry_id` is absent (Lua `nil`), never an empty string — `""` is truthy in
Lua, so the guard above would take the wrong branch and then fail.

Example — a document that composes a markdown doc from an entity plus its
graph neighbours:

```lua
-- scripts/docs/release_notes.lua
local entry = rela.get_entity(rela.document.entry_id)
print("# " .. (entry.properties.title or entry.id))
print()
for _, child in ipairs((rela.trace_from(entry.id, 2) or {children = {}}).children) do
  local e = rela.get_entity(child.id)
  if e then
    -- rela.url.form_edit builds an edit-form URL; rela.url.detail
    -- would be an alternative that links to the canonical detail page.
    -- rela.md.link emits [text](url) so we don't hand-concatenate markdown.
    local href = rela.url.form_edit("full_ticket", e)
    print("## " .. rela.md.link(e.id, href))
    print(e.content or "")
  end
end
```

Lua renders bypass the disk cache. In-process caching is available through
`rela.cache` (see [Lua Scripting → Cache](lua-scripting.md#cache) for
the full API). Memoized work is shared across HTTP requests within the
lifetime of the `rela-server` process. The cache namespace is the script
path, not the document's config key — shared helper scripts intentionally
share cache state across all documents that use them; if you need
doc-scoped keys, include `rela.document.id` in your cache key explicitly.

`rela.output({...})` in document mode emits a warning line into the
rendered document (captured stdout is the document body, so raw JSON in the
middle of markdown is almost always a mistake). If you need to output
data, use `print()`; if you're debugging, a warning line is usually fine.
A script that calls `rela.output` inside a loop will produce many warning
lines in the rendered output — that is intentionally loud.

### Links in rendered documents

Documents link to anywhere in the SPA by writing app-relative paths. The
goldmark→HTML step walks every `href="/..."` attribute and appends a
`return_to` query param. Every screen reachable from a document link
(entity detail, list, kanban, view, custom view, another document,
search, analyze) surfaces a "← Back" affordance — see
[Back navigation](#back-navigation) below.

| Target                | Write this in markdown                          | Notes                               |
|-----------------------|-------------------------------------------------|-------------------------------------|
| Edit an entity        | `[Edit](/form/full_ticket/TKT-001)`             | Adds `return_to=...`; stable `id="edit-tkt-001-<n>"` on the link for scroll-back |
| Create a new entity   | `[New](/form/full_ticket)`                      | Adds `return_to=...`; stable `id="create-full_ticket-<n>"` |
| Create with defaults  | `[New](/form/full_ticket?prop.status=open)`     | Preserves query + appends `return_to` |
| Link to entity detail | `[Detail](/entity/ticket/TKT-001)`              | Adds `return_to=...` — EntityView renders a Back button |
| Link to a list        | `[All](/list/all_tasks)`                        | Adds `return_to=...` — ListView renders a Back button |
| Link to a kanban      | `[Board](/kanban/sprint)`                       | Adds `return_to=...` — KanbanView renders a Back button |
| External link         | `[Docs](https://example.com)`                   | Untouched                           |

The rewriter is the single source of truth for `return_to` on emitted
HTML: any author-supplied `return_to` on an internal link is stripped
(with a warning) and replaced with one the server controls. The legacy
`edit://` / `create://` schemes log a warning and pass through unchanged
so downstream projects notice and migrate. Cached document renders
(`.rela/documents/<entry>-<document>-<hash>.html`) are `return_to`-free; the
rewrite happens after the cache read, so two viewers of the same entry
under different `return_to` values each get their own value rewritten
in.

### Back navigation

A view rendered from a document link shows a Back button that returns
the user to the source document. The button follows a simple
precedence:

1. `?return_to=<path>` — set by the rewriter. Validated by the
   open-redirect guard both server-side and client-side; unsafe values
   (protocol-relative `//evil.com`, percent-encoded separators,
   schemed URLs) are rejected silently.
2. `?from=<list-id>` — legacy affordance used by EntityView's scope
   navigation (Prev/Next through a list). When present, the Back
   button points to `/list/<id>` and is labelled `← <list title>` if
   the list is configured.
3. Neither — no Back button renders. The user navigated in directly
   (sidebar, bookmark), not from a back-able context.

Scope navigation (Prev/Next through a list) is independent of the Back
mechanism: if a user arrives at an entity via `?from=tasks&return_to=/doc`,
Back follows `return_to` (the document) while Prev/Next still walks the
`tasks` list and preserves `return_to` across in-list navigation.

### Building links from Lua: `rela.url`

Document scripts build URLs via the `rela.url` submodule. Each helper
corresponds to one route kind the SPA exposes. Helpers are pure string
builders — a typo in a form name produces a syntactically valid URL; the
404 surfaces in the SPA when the user clicks.

| Helper | Returns | Typical use |
|--------|---------|-------------|
| `rela.url.form_edit(name, entity)` | `/form/<name>/<entity.id>` | Edit-link for an entity, using form `<name>` |
| `rela.url.form_create(name, {relations, properties, query})` | `/form/<name>?…` | Create-link with pre-filled relations/properties |
| `rela.url.form_create(name)` | `/form/<name>` | Create-link with no pre-fill |
| `rela.url.detail(entity)` | `/entity/<entity.type>/<entity.id>` | Canonical entity detail page |
| `rela.url.list(name, query?)` | `/list/<name>?…` | Link to a configured list |
| `rela.url.view(name, entity)` | `/view/<name>/<entity.id>` | Custom view for an entity |
| `rela.url.kanban(name, query?)` | `/kanban/<name>?…` | Kanban board |
| `rela.url.document(name, entity)` | `/document/<name>/<entity.id>` | Render a different document for an entity |
| `rela.url.home(query?)` | `/dashboard?…` | App home |
| `rela.url.search(query?)` | `/search?…` | Full-text search |
| `rela.url.analyze(query?)` | `/analyze?…` | Graph analysis |
| `rela.url.settings(query?)` | `/settings?…` | App settings |
| `rela.url.conflicts(query?)` | `/conflicts?…` | Git conflicts |

Every web app route has a typed helper. The `query?` parameter on
non-form helpers is an optional flat table of `{key = value}` pairs —
no `{query = {...}}` wrapping.

`form_edit` and `form_create` are split (not one overloaded `form(...)`) so
an author who writes `rela.url.form_create("x", {id = "prefill-x"})` meaning
"create with a prefilled id property" gets a create form — not silently
routed to edit mode on the basis of a structural check of the opts table.

`form_create`'s opts table keeps the three-sub-key shape (`relations`,
`properties`, `query`) because it has three distinct semantics — the
helper adds the `rel.` and `prop.` prefixes the form expects, and
`query` is for passthrough.

Examples:

```lua
local ticket = rela.get_entity("TKT-001")

-- Edit the ticket in the "full_ticket" form.
rela.url.form_edit("full_ticket", ticket)
-- → "/form/full_ticket/TKT-001"

-- Create a new ticket pre-filled with relations and properties. Relation
-- and property names are taken from the schema; the helper adds the
-- "rel." / "prop." prefixes the form expects.
rela.url.form_create("create_ticket", {
  relations  = {parent = ticket.id, assignee = "actor-me"},
  properties = {status = "open", priority = "high"},
})
-- → "/form/create_ticket?prop.priority=high&prop.status=open&rel.assignee=actor-me&rel.parent=TKT-001"

-- Canonical detail page — no form choice, always safe.
rela.url.detail(ticket)
-- → "/entity/ticket/TKT-001"

-- Singleton with a query param.
rela.url.search({q = "pseudoniem"})
-- → "/search?q=pseudoniem"
```

Form links get a `return_to` query parameter injected by the document
link rewriter so submitting the form returns the user to the document.
`return_to` is reserved — setting it in any helper's query table is
rejected with a Lua error.

#### Pre-filling a create form

`form_create` accepts three kinds of defaults in its opts table; each
maps to a query-param convention the create form reads on mount:

| Opts key     | Query form       | What the form does on mount                          |
|--------------|------------------|------------------------------------------------------|
| `relations`  | `rel.<name>=<id>` | Adds `<id>` to the named relation's targets          |
| `properties` | `prop.<name>=<v>` | Sets the property's initial value                    |
| `query`      | `<k>=<v>`         | Passed through verbatim (use for custom URL params)  |

The form applies these defaults only on initial mount; the user can
still edit or clear each field before submitting. Multiple values for
the same relation accumulate (call `form_create` with a list-shaped
value only if the schema permits multi-target for that relation).

```lua
-- A "+ Add sub-ticket" link that pre-selects the parent and puts the new
-- ticket straight into the correct category:
rela.url.form_create("create_ticket", {
  relations  = {parent = ticket.id, ["belongs-to"] = ticket.properties.category},
  properties = {priority = "medium", reporter = "actor-me"},
})
```

Defaults set via link query string are overlaid on top of the project's
`.rela/user-defaults.yaml` and schema-level defaults; the order is
covered in the **User defaults** section earlier in this guide.

### Caching and live-reload

- **Command renders** are cached on disk
  (`.rela/documents/<entry>-<document>-<hash>.html` and `.md`). The hash
  includes only the entry entity, so the cache refreshes when the entry
  entity changes. Old files are not removed.
- **Script renders** are not cached on disk. Use `rela.cache.memoize` inside
  your script to share work across requests within the same server process.
- **SSE live-reload** refreshes a document when the entry entity changes.
  Multi-entity composition (a script that walks 20 related tickets) will
  only re-render when the **entry** entity changes, not the walked ones.
  The refresh button in the UI is the escape hatch. Explicit dependency
  tracking is planned.
- **Standalone documents** have no entry entity, so neither the disk cache nor
  entry-scoped reload applies. They are script-only (use `rela.cache.memoize`),
  and the same limitation applies more broadly: a standalone report
  is refreshed on demand.

### Security notes

- Document scripts run in the same sandbox as action scripts: no `io`, no
  `os`, no `debug`; file writes are confined to `output/` via
  `rela.write_file`. Treat Lua scripts as trusted code.
- The HTTP handler enforces `entity_type:` on every request: a document
  configured for `entity_type: release` cannot be rendered against a
  ticket, even if the caller bypasses the frontend filter.
- The two URL shapes are not interchangeable: requesting an entity-anchored
  document without an id, or a standalone document with one, is a 400. Neither
  falls back to rendering against a guessed or empty entity.
- Document scripts read through the same ACL-gated reader as the rest of the
  API, so a standalone document renders only what its caller may already see —
  it is not a way to bypass read gating. Add `permission:` when the aggregate
  itself should be restricted (see "Gating a document").
- Rendered markdown uses goldmark's `html.WithUnsafe` — the frontend
  (DOMPurify) is the sanitization boundary. If you add another consumer of
  the rendered HTML (PDF export, copy-HTML button, etc.), it must add its
  own sanitization.

### Config hot-reload

Editing `app.yaml` to change a document's `script:` or `command:`
takes effect on the next request; open document panels pick up the new
renderer on their next reload. A reload that fails its checks, for example
because the new `script:` does not exist, keeps the previous config. See
"Reloading the file while the server runs".

## Calendar feeds

Feeds publish your entities as subscribable calendars. A feed is served as
iCalendar (`.ics`) and JSON at `/api/v1/_feeds/<name>.<ext>`, so a calendar app
(Apple Calendar, Google Calendar, Thunderbird, …) can subscribe to a URL and see
your tasks, deadlines, or events — each linking back into the data-entry app.

Feeds are declarative: you map entity properties to calendar fields. No scripting.

```yaml
feeds:
  tasks:                          # → /api/v1/_feeds/tasks.ics and .json
    meta:
      name: "PIM tasks"           # calendar display name (default: the feed key)
      color: "#C2185B"            # optional calendar color
      description: "Open tasks"   # optional
    sources:
      - entity_type: task
        where:                    # filter clauses, ALL ANDed (see below)
          - "status != done"
          - "due_date != "        # only tasks that have a due date
        date: due_date            # date property → the event's day
        summary: title            # property → event title (optional; see below)
        description: notes        # property → event description (optional)
        alarm: "-PT9H"            # optional reminder, 9h before (RFC 5545 duration)
        rrule: "FREQ=DAILY"       # optional recurrence (see below)
```

### Sources and merging

A feed has one or more **sources**. Each source projects a single entity type
into events. All sources merge into one calendar — so a single calendar can mix
`meeting` and `party` entities, each mapped its own way:

```yaml
feeds:
  social:
    sources:
      - entity_type: meeting
        where: ["status != cancelled"]
        date: date
        summary: title
      - entity_type: party
        date: date
        summary: name
```

Multiple sources are also how you express **OR**: the filter language has no
`or`, so "high-priority tasks OR overdue tasks" is two sources over the same type.

### Source fields

| Field | Required | Meaning |
|-------|----------|---------|
| `entity_type` | yes | The entity type to project. |
| `where` | no | A list of filter clauses, all ANDed. Empty = all entities of the type. |
| `date` | yes | A **date**- or **datetime**-typed property mapped to the event start. A `date` property yields an all-day event; a `datetime` property yields a **timed** event (rendered in UTC). Entities without a value are skipped. |
| `end_date` | no | A property for the event's end. Must be the **same kind** as `date` (both `date` or both `datetime`) — a feed event is all-day or timed, not a mix. Omit for single-day / no-end events. |
| `summary` | no | A property mapped to the event title. Defaults to the entity type's display property. |
| `description` | no | A property mapped to the event description. |
| `alarm` | no | A static RFC 5545 duration (e.g. `-PT9H`, `-P1D`) for a reminder before the event. |
| `rrule` | no | A recurrence rule — see below. |

### Filters (`where`)

`where` uses the same filter language as lists. It is a **list of
`property operator value` clauses, all ANDed** — there is no OR, NOT, or
parentheses (use multiple sources for OR). Operators: `=` (glob), `!=`, `<`,
`<=`, `>`, `>=`, `=~` (regex), `~` (fuzzy). Dates compare chronologically:

```yaml
where:
  - "due_date >= 2026-01-01"   # typed date comparison (unquoted value)
  - "due_date != "             # existence: "!=" with an empty value = "has a value"
  - "status != done"
```

### Recurrence (`rrule`)

`rrule` makes a source's events repeat. Its value is interpreted by **syntax**:

- A value containing `=` is a **literal** RFC 5545 rule applied to every event:
  `rrule: "FREQ=DAILY"`, `rrule: "FREQ=WEEKLY;COUNT=10"`. Validated at load.
- A **bare property name** reads the rule from that property per entity:
  `rrule: recurrence` (where `recurrence` holds an RRULE string). An invalid
  value in the property is dropped for that event rather than breaking the feed.

A common use is keeping open items visible: an **unbounded** `rrule: "FREQ=DAILY"`
makes each event repeat from its date onward, so an overdue task stays on today's
calendar until it leaves the feed (e.g. your `status != done` filter drops it
once done). An unbounded daily rule paints an all-day block on every future day
for each matching entity — use `;COUNT=N` or `;UNTIL=…` to bound it if that's too
dense.

### The events

Each entity becomes one event — **all-day** when the `date:` source is a `date`
property, or **timed** (a UTC `DTSTART` with a time-of-day) when it is a
`datetime` property:

- **UID** is `<type>--<id>@rela`, stable across refreshes so a calendar client
  tracks the same event over time. On a faced type the id carries the face
  the world served (`policy--POL-1@published@rela`), so a different face is a
  different event.
- **Deep link** — every event carries an absolute `URL` back to the entity in the
  data-entry app (Apple Calendar shows it in the event's Get Info panel).
- **JSON** — the same feed at `.json` returns `{ name, color, events: [...] }`
  for non-calendar consumers (a menubar plugin, a notification script).

### Serving and access

Point your calendar app at
`http://<host>:<port>/api/v1/_feeds/<name>.ics`. The endpoint applies the
server's ACL in both dimensions: an entity the request's principal may not read
is absent from the feed, and a property hidden from them by a `visible:` grant is
omitted from the event it would otherwise appear in.

Field redaction applies to what the event **renders**, not to which entities the
feed selects. A `where:` clause is evaluated against the unredacted entity on
purpose — otherwise a hidden property would read as empty inside the filter, and
the same feed would contain different events for different readers. Which
entities a feed selects is an operator-authored decision; what their fields say
is the reader's business.

One consequence worth knowing: if a feed is anchored on a date property that a
reader may not see, entities have no usable date for them and drop out of that
reader's calendar entirely. That is deliberate — an event whose date you may not
read is not one you should be shown.

On a plain localhost server there is no authentication — the feed is readable by
anything that can reach the port, which is appropriate for a single-user local
setup (bind to `127.0.0.1`). Exposing feeds on a network is a deployment concern;
see the server security guide.

## Custom apps

Custom **apps** let you extend the data-entry web app with your own HTML+JS
applications — dashboards, specialized forms, domain mini-tools — without
forking the SPA or writing Go. An app runs inside a locked-down sandboxed
iframe and talks to the existing REST API through a host-managed
`MessageChannel` bridge, so **an app can only ever do what the logged-in user
can already do**.

### Authoring

The quickest start is the scaffold command, which creates a working,
bridge-wired starter app you can edit:

```bash
rela apps new my-dashboard
# → apps/my-dashboard/index.html  (open /app/my-dashboard)
```

An app is a **folder** under the project's `apps/` directory (alongside
`actions/`, `scripts/`, `templates/`) containing an `index.html`. There is no
separate config:

```text
apps/ticket-counter/
  index.html          →  /app/ticket-counter   (id = folder name)
  app.js              (any sibling files: js, css, images, fonts…)
  style.css
```

The **id** is the folder name and must match `^[a-z0-9_-]{1,64}$`. A folder is
a live app iff it contains `index.html`. The app declares itself via `<meta>`
tags in `index.html`'s `<head>`:

```html
<head>
  <!-- REQUIRED: which bridge contract this app targets -->
  <meta name="rela-app:bridge-version" content="1">
  <meta name="rela-app:label" content="Ticket Counter">
  <meta name="rela-app:title" content="Ticket Counter">
  <meta name="rela-app:description" content="Counts tickets by status">
  <!-- the bridge SDK (window.rela); served at the app's own path -->
  <script src="_rela.js"></script>
</head>
```

`label` (falling back to `title`, then the id) is the sidebar entry; `title`
and `description` are cosmetic. **The app must include `<script
src="_rela.js"></script>`** to get the `rela.*` bridge — rela serves it at the
app's own `_rela.js` path.

**Bridge version (required).** `rela-app:bridge-version` declares the version of
the bridge/SDK contract your app was written against (currently `1`). The
server refuses to serve an app that omits it or asks for a *newer* bridge than
the server provides (a `422` with a clear message, and the app won't appear in
the sidebar) — so a breaking bridge change in a future rela can't silently make
an old app call methods that no longer exist. When the bridge gains a breaking
change the version bumps and rela keeps serving older-versioned apps against a
compatible SDK.

The app and its files are served from `/api/v1/_apps/<id>/`, so reference
sibling assets with **relative** URLs (`<script src="app.js">`, `<img
src="logo.png">`).

### Scripts and styles must be separate files

An app's Content-Security-Policy does **not** allow `unsafe-inline`, so these
are blocked and will silently do nothing:

```html
<style>body { margin: 0 }</style>          <!-- blocked -->
<script>console.log('hi')</script>         <!-- blocked -->
<div style="margin: 1rem">…</div>          <!-- blocked -->
<button onclick="save()">Save</button>     <!-- blocked -->
```

Put them in sibling files and use classes instead:

```html
<link rel="stylesheet" href="app.css" />
<script src="app.js"></script>
```

```js
// in app.js
document.getElementById('save').addEventListener('click', save)
```

`rela apps new` scaffolds exactly this layout, so a generated app works without
changes. A blocked resource shows as a CSP violation in the browser console —
if a style or handler seems to be ignored, check there first.

**Why.** An app already runs with `allow-scripts`, so this is not what stops an
app doing what it wants; the data boundary is the path-scoped CSP plus
`connect-src 'none'` plus the bridge. Barring inline code protects an app from
*its own* bugs: if your app builds DOM from entity data with `innerHTML`, a
`<script>` or `onerror=` smuggled in through that data is blocked rather than
executed. Escape your own output regardless — the CSP is the second line, not
the first.

**Publish / unpublish.** A folder with an `index.html` is live. To take an app
offline without deleting it, rename the folder (e.g. `ticket-counter` →
`_ticket-counter`, which fails the id rule) or remove its `index.html`.

### Matching rela's look (optional `_rela.css`)

To render consistently with the rest of the app, opt into rela's styling by
linking the served stylesheet:

```html
<head>
  <link rel="stylesheet" href="_rela.css">
</head>
```

(`_rela.css` is a relative URL — it resolves against the app's own base,
`/api/v1/_apps/<id>/`, same as your other sibling assets.)

`_rela.css` provides three things:

- **Theme tokens** — CSS custom properties for colors (`--text-color`,
  `--bg-color`, `--card-bg`, `--border-color`, `--accent-color`,
  `--error/success/warning/info-color`, the `--badge-*` set), surfaces, and
  borders. Use them in your own CSS (`color: var(--text-color)`) so the app
  matches the host palette.
- **Typography** — `--font-family` (the host UI font) and a small size scale
  (`--font-size-sm` / `--font-size-base` / `--font-size-lg` / `--font-size-xl`).
  Linking `_rela.css` applies `--font-family` and `--font-size-base` on your
  app's `<html>` automatically, so text matches the host instead of the
  browser's default serif — a sandboxed app iframe is a separate document with
  no inherited typography. Use `var(--font-size-lg)` etc. for headings; override
  per-element whenever you like.
- **Base controls** — three atomic classes: `.btn` / `.btn-primary` (buttons),
  `.input` (text inputs), `.card` (a bordered surface). These are deliberately
  minimal; build anything more structural (tables, selects, modals) yourself
  using the tokens.

**Dark mode follows the host automatically** — when the user switches the data-
entry theme, rela toggles the same `dark` class on your app's `<html>` element
(`document.documentElement`, matching the SPA's own `:root.dark`), and the
tokens flip. No work needed beyond linking `_rela.css` and using `var(--…)` for your
own colors. Opting in is entirely optional; an app that wants full control of
its look simply doesn't link it.

### Editing markdown (optional `<rela-editor>`)

Apps that edit entity body content can embed rela's own markdown editor rather
than building one. Opt in with a script tag, then use the element:

```html
<head>
  <script src="_rela.js"></script>
  <script src="_rela-editor.js"></script>
</head>
<body>
  <rela-editor id="body" placeholder="Write markdown"></rela-editor>
</body>
```

It is the same WYSIWYG editor the data-entry forms use: a formatting toolbar,
table controls, and `@` completion for entity references. It renders into the
page normally, so your own CSS lays it out like any other block element.

Kept separate from `_rela.js` so only apps that want an editor pay for it.

**The element's API is deliberately small**, because it is what lets rela change
the editor underneath without breaking your app:

| | |
|---|---|
| `value` | property — get/set the markdown text, exactly as written |
| `placeholder` | attribute — plain text shown while empty (read once, at mount) |
| `readonly` | attribute — present to make the editor read-only |
| `input` | event — fired on every change |
| `change` | event — fired on blur, only if the content actually changed |
| `focus()` | method — put the cursor in the editor |

Everything else is an implementation detail and may change: which editor is
underneath, what the toolbar looks like, what DOM it generates. Read and write
`value`, listen for `input` and `change`, and your app keeps working. (The
editor has already been replaced once, and apps written against this API needed
no edit.)

```js
var editor = document.getElementById('body');

rela.whenReady(async function () {
  var res = await rela.get({ type: 'ticket', id: 'TKT-001' });
  editor.value = res.data.content;

  // `change` fires on blur after a real edit — a click-away with nothing
  // changed does not fire it, so this will not save on every focus loss.
  editor.addEventListener('change', async function () {
    await rela.update({
      type: 'ticket', id: 'TKT-001', patch: { content: editor.value },
    });
  });
});
```

Three behaviours are worth knowing:

- **Setting `value` from code is silent.** It fires no `input` event, matching a
  native `<textarea>`. Loading content into the editor therefore cannot trigger
  an autosave loop.
- **An unedited body comes back untouched.** A WYSIWYG editor re-writes the
  markdown it parses, so opening a body and saving it could otherwise rewrite
  tables, headings and list markers for no reason. As long as the user has not
  edited anything, `value` returns the original bytes exactly.
- **Once the user edits, the whole body is rewritten to normal form.** Tables
  are repadded to their column widths, `Setext`-underlined headings become `##`,
  list markers are normalised — including in parts of the document the user
  never touched. The meaning never changes, only the formatting. This is what
  editing a parsed document means, and it is worth knowing if you diff what you
  store.
- **Entity references show as plain IDs.** In the data-entry form a `` `TKT-001` ``
  reference renders as the entity's title; here it stays the ID. Titles are
  per-user information that only the server can decide you may see, and the app
  bridge has no call that returns them, so showing one would mean guessing.

### The `rela` bridge

Inside the iframe, a `rela` object (from `_rela.js`) gives the app a
promise-based, closed set of methods that forward to the REST API over the
`MessageChannel`:

| Method | REST operation |
|---|---|
| `rela.schema()` / `rela.config()` | schema + data-entry config |
| `rela.list({type, params})` | list entities of a type |
| `rela.get({type, id, params})` | fetch one entity |
| `rela.search({query, type, page?})` | search; one page of at most 1000 rows, `meta.has_more` says a later `page` holds more |
| `rela.analyze()` | run the analysis checks |
| `rela.templates({type})` | entity templates |
| `rela.position({id, scope})` | prev/next within an ordered set |
| `rela.create({type, entity})` | create an entity |
| `rela.update({type, id, patch, etag})` | update an entity |
| `rela.delete({type, id})` | delete an entity |
| `rela.relationCreate({type, id, relation, targetId, meta?, direction?})` | link entities |
| `rela.relationUpdate({type, id, relation, targetId, meta, direction?})` | edit a relation's properties |
| `rela.relationDelete({type, id, relation, targetId, direction?})` | unlink entities |
| `rela.action({actionId, entityId?, entityType?})` | run a registered Lua action |

This is a **closed set** — an app cannot ask the host to fetch an arbitrary
URL. Reads are scoped to the user's read permissions; writes go through the
normal write path (re-authorized and audited). A denied call rejects with an
error the app can catch. The SDK signals readiness with a one-time
`rela:ready` event; calls made before then are queued.

Minimal app (`apps/hello/index.html`):

```html
<!doctype html>
<html>
  <head>
    <meta name="rela-app:bridge-version" content="1">
    <script src="_rela.js"></script>
  </head>
  <body>
    <div id="out">loading…</div>
    <script>
      window.addEventListener('rela:ready', async () => {
        const res = await rela.list({ type: 'ticket', params: { per_page: 200 } });
        document.getElementById('out').textContent = res.data.length + ' tickets';
      });
    </script>
  </body>
</html>
```

### Security model

Apps run untrusted code, so the data-entry server and SPA lock them down:

- **Sandboxed iframe** — `sandbox="allow-scripts allow-forms"`, never
  `allow-same-origin`. No `localStorage`/parent-DOM access. The app loads from
  its own served path (`/api/v1/_apps/<id>/`) so its files resolve, which makes
  it same-origin with the API — so its confinement is the CSP, not the origin.
- **Path-scoped Content-Security-Policy (header)** — every resource directive
  is scoped to the app's **own** absolute subpath (e.g. `script-src
  https://host/api/v1/_apps/<id>/`), **not** `'self'` (which would include
  `/api/`, letting `<img src="/api/v1/tickets/x">` pull data). `connect-src
  'none'` means the app's own JS cannot `fetch`/`XHR`/WebSocket anything — so it
  **cannot reach `/api/` directly**. `form-action 'none'` + the sandbox block
  form/navigation exfil.
- **Bridge-only data path** — with `connect-src 'none'`, the only route to the
  API is the `MessageChannel` bridge (a message post, not a network request,
  so CSP doesn't block it). The bridge exposes only the closed method set above
  and is the per-app capability chokepoint.
- **No app-specific permissions (yet)** — an app is a UI shell. Its reads and
  writes are gated exactly like the SPA's own, so it can do nothing the user
  couldn't already do. (The bridge is where a future per-app restriction —
  e.g. read-only — would be enforced.)

**Trust level.** The sandbox protects the *browser* — it does **not** limit
what an app can do to your *data*. Because an app runs as the logged-in user,
its code can perform any create/update/delete/link the user can, and can invoke
any registered Lua action via `rela.action`. Treat an app folder with the
**same review rigor as a `scripts/` Lua action**: it is code, not content. Apps
live as files in `apps/`, versioned in git, and should go through the same
review as any other code.

## Worlds in the web app and API

If your schema declares faces and worlds, every read in the web app and the
HTTP API happens in a **world**: a declared rule that picks one face of each
entity, or leaves the entity out. The
[Schema Reference](schema.md#content-states-and-worlds) lists the schema
keys, and the guide
[How To Publish Content with Faces and Worlds](content-states.md) walks through
a complete setup. This section covers what the web app and the API do with a
world once it is declared.

A project that declares no worlds is unaffected by everything below.

### Browsing default (`app.default_world`)

A request whose URL carries no `?world=` lands in the world named by the
top-level `default_world:` key in `schema.yaml` (see
[Schema](schema.md#the-default_world-key)):

```yaml
default_world: published
```

A handbook should land readers in the world holding the published text.

`default_world` in the `app:` block of `app.yaml` is the older spelling
and is deprecated. It must name the schema's default world. Any other value
fails the load. It does not replace the schema key, which a schema with more
than one world must set: move the value to `schema.yaml` and remove it here.

`default_world` is presentation, not policy. It grants nothing: the world's
read grant is re-checked on every request exactly as for an explicit `?world=`,
so pointing it at a world a role may not read yields that world's ordinary
empty result. The server applies it to `curl` and to the browser alike, but
only on read requests and only on the routes listed under
[Routes that serve a world](#routes-that-serve-a-world). Passing
`?world=default` explicitly still selects the unresolved default world.

### World switcher (`app.world_switcher`)

The sidebar header shows a world switcher when the schema declares two or
more worlds the reader can select. `app.world_switcher` decides whether it
renders:

```yaml
app:
  world_switcher: none
```

| Value | Effect |
| --- | --- |
| `header` | Default. The switcher renders in the sidebar header. |
| `none` | No switcher. Readers still reach other worlds through links that carry `?world=`, and an entity page still offers its other faces. |

Any other value fails the load. Unknown keys in `app:` are ignored, so check
the spelling. The switcher shows each world's `label:` from `schema.yaml` and
leaves out worlds with `hidden: true` (see
[Schema](schema.md#declaring-worlds)). Two or three visible worlds render as a row
of links, more as a select. The setting is presentation only: it changes no
read grant.

### Creating into another world (`create_world`)

When a list is shown in a world that does not select the face a new entity is
created in, the entity has no face in the world on screen and the author would
be redirected to a page saying so. `create_world` on the list names the world
the create button opens its form in:

```yaml
lists:
  policies:
    entity_type: policy
    create_form: new_policy
    create_world: editorial
```

The form carries that world onto the post-create redirect, so the author lands
on the draft they just made. It is on the list rather than on the form because
the same form can be reached from several places, and which face a new entity
starts in belongs to the workflow that opened it. Leaving it empty opens the
form in the list's own world. It must name a declared world, and the button is
shown only if the caller may read the target world.

### What a world-bound page shows

In a non-default world the web app behaves as follows. One rule governs every
sentence it shows about worlds and faces: **the words are the operator's, or
there are none.** The app has no text of its own for any of this — "face",
"world" and "default" are storage vocabulary a reader never chose — so each
note below appears only when `schema.yaml` declares it.

- The world is part of the URL as `?world=<name>`, so a world-bound page is a
  shareable link that survives a reload. Changing world resets pagination and
  adds a browser history entry.
- The top of the page shows the world's `banner:` when declared. A list or
  board of a type that declares faces adds the world's `messages.projection`
  when declared; a type without faces has one state in every world, so its
  lists carry no note.
- Every write goes to the **address** of the row on screen, face included (see
  [Addressing a face directly](#addressing-a-face-directly-idface)). The Edit
  button opens the form on that address, inline edits and checkbox toggles
  patch it, drag-and-drop on a board or calendar writes it, and Delete removes
  it. Whether a write is offered is `_actions` on the response, which the
  server computes for the face it served: an entity served at its published
  face reports `update: false` unless a grant names that face. A detail page or
  edit form showing a face the caller may not write shows that face's
  `messages.read_only` when declared, and otherwise looks like any other
  permission denial. A detail page showing a face that declares
  `messages.notice` carries that sentence regardless of `_actions` — it says
  something about the document ("this is a draft, not yet in force") rather
  than about the reader, so it also appears on a face the caller may freely
  edit. A face declaring both shows `notice` first.
- A **View Published** button, or a menu when the entity has several other
  faces, switches to another face by navigating to its address (`_faces[].ref`)
  in the same world. It appears on every screen that has faces, including the
  default world, because an author on the draft wants to see what readers see.
- A row or card served a **stand-in** (a face reached through
  `otherwise: default`, or through a later entry in the chain than the first)
  carries a badge with the world's `messages.stand_in` when declared, typically
  `{face}`. A first-choice hit shows no badge. The badge appears on list rows,
  kanban cards, and each related entity on a detail page.
- An entity that exists but has no face in the world renders one of the faces
  the caller may read, with the world's `messages.absent` when declared. With
  `on_absent: {redirect: <world>}` the app navigates to that world instead.

A detail page shows one button per copy definition whose source is the face on
screen and that the caller may invoke, for example **Publish** on a draft
policy, in whichever world the draft is being read. A caller without the guard
permission sees no button rather than a disabled one. After a successful copy,
the app shows the copy's `on_success.message` (or its label) and lands per
`on_success.landing`: the face it wrote by default, `stay` to reload in place,
or a declared world or face.

A kanban board is a projection too. Each card is one entity at the face the
world resolved, and an entity with no face in the world has no card. Cards
move: a drag writes the face the card shows, and a card whose face the caller
may not write refuses the drag.

### Next actions and worlds

A next-action source takes two world keys, and they answer different
questions:

```yaml
next_actions:
  finished-draft:
    band: blocking
    source_world: editorial
    query: "type:policy prop:status=done"
    suggest: "The draft of {title} is marked done. Ready to publish it?"

  translate-procedure:
    band: housekeeping
    source_world: site-nl
    visible_worlds: [site-nl]
    query: "type:procedure prop:readiness=drilled"
    suggest: "{title} is drilled. Is the Dutch site's copy up to date?"
```

`source_world` is the world the candidate query runs in. It is declared per
source and never taken from the request, because a suggestion is almost always
about unfinished work, which is exactly what a `published` world leaves out.
`visible_worlds` is an allow list of worlds the suggestion may be displayed in.
Unset, it matches every world. It is presentational only: candidates pass the
caller's read gate regardless, and nothing should rely on this list to hide
content.

### Selecting a world over the API

The API takes `?world=<name>` on the entity list and the single-entity read:

```http
GET /api/v1/pages?world=published
GET /api/v1/pages/PAGE-1?world=published
```

Omitting the parameter serves the configured `default_world`, or the default
world when none is configured. `?world=default` always serves the default
world.

Reading a non-default world requires a role holding `read: [world:published]`
in `acl.yaml`. An ordinary `read: [page]` grant covers the default world only.
A principal without the grant receives an **empty result**, deliberately
indistinguishable from a world that holds nothing they may read. Whether an
entity exists in a world is exactly what publication controls, so the API does
not confirm it. An undeclared world name is a `400` that names the world,
because world names are configuration in your repository rather than secrets.

### Discovering worlds and faces

`GET /api/v1/_schema` lists the declared worlds:

```json
"worlds": {
  "default":   { "readable": true, "default": true },
  "published": { "select": ["published"], "otherwise": "exclude",
                 "banner": "Published — this is what readers see", "readable": true },
  "site-nl":   { "select": ["nl", "en"], "otherwise": "default", "readable": false }
}
```

Every declared world is listed for every caller, with its `banner`, `messages`
and `on_absent` verbatim from the schema. `readable` says whether *this*
caller may select it. A world you may not read is marked rather than hidden, and
selecting it anyway returns an empty result rather than an error. The same
response reports each type's declared faces under `entities.<type>.faces`,
plus the configured `default_world`. Like the world list, this is schema: it says `policy` declares `draft` and `published`,
never which faces a particular policy has.

### Knowing which face you got (`_world`)

A single-entity read carries the provenance of the face it served:

```json
"_world": { "name": "site-nl", "face": "en", "via": "chain", "chain_position": 1 }
```

| Field | Meaning |
| --- | --- |
| `name` | The world the response was resolved in. `default` for the implicit default world. |
| `face` | The declared name of the face that was served. Empty when the served face has no declared name. |
| `via` | The rule that chose the face: `unscoped` when no resolution was applied (a type without faces, the default world, or a face the request addressed as `ID@face`), `chain` when a face the world selects exists, `fallback-default` when `otherwise: default` substituted a faceless type's single state. |
| `chain_position` | The zero-based index of the served face in the world's chain. Present only for `via: chain`. |

Position `0` means the world got its first choice. Any later position is a
stand-in, as in the example, where `site-nl` asked for Dutch and served English.
`fallback-default` is a stand-in too. The bytes alone do not tell you which one
you got, which is why the field exists. There is no `excluded` value: an entity
the world excludes produces no response to carry it.

Entities inside a view response carry the same block, so a view can badge each
related entity independently.

### Other faces and copy offers (`_faces`, `_copies`)

A single-entity read also carries two lists a client needs to render the
controls described above.

`_faces` lists the entity's **other** faces, each with its stored coordinate,
display label and address:

```json
"_faces": [
  { "face": "published", "label": "Published", "ref": "POL-1@published" }
]
```

`ref` is the path segment that reads that face literally under any world, so a
client links to a face without working out which world leads with it. Every
face of a faced type is spelled `ID@face`, the same name the schema declares.
`_faces` reports
existence only: whether the caller may read a world is a role-level grant
already answered by `_schema`. Which faces a given entity has is data, so
`_faces` appears only on a response the caller was already cleared to read.

`_copies` lists the copy definitions whose `from:` matches the face being
served:

```json
"_copies": [
  { "name": "publish", "label": "Publish", "targetFace": "policy@published",
    "sameEntity": true, "allowed": true }
]
```

`allowed` reports whether this caller may invoke the copy on this entity right
now, and `reason` names why not when it is `false`. The verdict is computed by
the same authorization path the invoke uses, so it cannot drift from what the
write does, but it is a hint for rendering and never a boundary. Only copies
between faces of the same entity are offered. Copies that create a different
entity are supported by the invoke endpoint but not listed here.

`checks: true` marks a copy that names validation rules under
`guard.validations`. Those rules run only when the copy is invoked, so
`allowed` does not cover them, and an allowed copy may still be refused with
the rule messages.

### Invoking a copy

A copy is invoked by name:

```bash
curl -s -X POST http://localhost:8080/api/v1/_copies/publish \
  -H 'Content-Type: application/json' \
  -d '{"source_id": "POL-1"}'
```

The body names the source entity, and `target_id` when the definition creates a
different entity. A request can never describe a mapping; it chooses a
registered name, which is what keeps the guard meaningful. A successful invoke
returns what was written:

```json
{ "definition": "publish", "entityId": "POL-1", "face": "published", "created": true }
```

`created` is `true` when the copy brought the target face into existence and
`false` when it overwrote one. The copy writes only the edges the caller could
create by hand: an edge to an entity the caller cannot read, or one the
relation affordances or the ACL refuse, is skipped without a mention in the
response. Likewise `replace` removes only the target edges the caller could
remove by hand, and leaves the others. A caller who lacks the guard permission receives
a `403` naming it. A source the caller may not read produces the same `404` as
a source that does not exist. Any other refusal, such as an unknown definition
or a cross-entity copy without a `target_id`, is a `422`.

A copy refused by its `guard.validations` answers `422` with type
`copy_guard_failed` and one entry in `errors[]` per finding:

```json
{
  "type": "https://rela.dev/errors/copy_guard_failed",
  "title": "Copy refused",
  "status": 422,
  "errors": [
    { "source": { "pointer": "" }, "code": "rule",
      "detail": "risks-treated", "message": "RISK-12 has no treatment plan" }
  ]
}
```

`detail` names the rule and `message` is the text to show the caller. The
code is `rule` for a violation and `rule_unchecked` for a rule that could not
be judged, such as a script error or a source property hidden from the
caller.

A copy also runs the triggers of the face it writes (see
[Triggers on a copy](flows.md#triggers-on-a-copy)). A value a
trigger sets must make a legal state change, or the copy is refused as an
ordinary update with that change would be, and nothing is written. When an
trigger step after the write fails, the copy stays written and the response
carries a warning:

```json
{ "definition": "publish", "entityId": "POL-1", "face": "published", "created": true,
  "warnings": [{ "code": "follow_up_failed", "detail": "the copy was written; an automation step after it failed" }] }
```

### Converting an entity

The entity response carries `_conversions` offers, including the target type
and whether the caller may invoke each configured conversion. The web app
shows a form for an allowed offer. Before saving, it posts to the conversion's
`/preflight` endpoint, which reports required target properties, relation
mapping effects, and relations that will be dropped. Dropped relations require
explicit confirmation.

```bash
curl -s -X POST http://localhost:8080/api/v1/_conversions/note-to-task/preflight \
  -H 'Content-Type: application/json' \
  -d '{"source_id":"NOTE-1"}'

curl -s -X POST http://localhost:8080/api/v1/_conversions/note-to-task \
  -H 'Content-Type: application/json' \
  -d '{"source_id":"NOTE-1","properties":{"title":"Follow up"}}'
```

The server applies the operator's mapping, rechecks the `convert:` ACL, and
returns the new id. Rename aliases keep old id links resolving, and the rename
history hook records the old id as the predecessor. A relation the mapping
cannot preserve is reported before the entity changes.

The preflight response also carries `moves`: one `{source_face, target_face}`
pair per face, saying where its comments and history go.

| Situation | Response |
| --- | --- |
| No `convert:` grant on a readable source | `403` |
| Removing a relation the caller may not delete | `403` |
| Supplying a value for a field the caller may not write | `403` |
| Source not found, or no face of it is readable | `404` |
| Target id already taken | `409` |
| A face or a mapped field is unreadable, a required value is missing, a `unique:` value is taken, or the plan is otherwise invalid | `422` |

### Converting a task item

The entity response carries `_task_item_conversions`: one offer per
[task-item recipe](schema.md#declaring-task-item-conversions) declared for
the entity's type, with `name`, `label`, the target type `to`, the `item` mode
(`link` or `remove`), and whether the caller may run it (`allowed`, with a
`reason` when not). The field is absent when the type has no recipes. The body
editor shows a convert button on each task item when at least one offer is
allowed. Create forms do not show it.

The button posts the item's text to the recipe's `/preflight` endpoint, which
lists the required target properties the recipe leaves empty. If there are
any, the editor asks for them. Unlike a form create, the conversion refuses a
required property left empty instead of saving it with a warning, because the
preflight has already asked for it. The editor then posts to the recipe:

```bash
curl -s -X POST http://localhost:8080/api/v1/_task_item_conversions/subtask/preflight \
  -H 'Content-Type: application/json' \
  -d '{"source_id":"TKT-1","text":"Write the migration"}'

curl -s -X POST http://localhost:8080/api/v1/_task_item_conversions/subtask \
  -H 'Content-Type: application/json' \
  -d '{"source_id":"TKT-1","text":"Write the migration","properties":{"owner":"bob"}}'
```

The request body takes `source_id`, `source_face` (required for a faced
source), `text` (the item's line) and `properties` (values for the required
fields only). The response names the new entity: `entity_id`, `entity_type`,
`face` for a faced target, `title`, the `item` mode, and any `warnings`.
`title` comes from the
same per-principal lookup as reference titles, so it is empty when the caller
may not read the new entity's title. The editor then links or removes the item,
and the body saves as an ordinary edit.

`warnings` holds the create's soft validation findings, as on any create. It
also holds `follow_up_failed` when the entity and relation were saved but a
step after the save, such as a trigger, failed. The entity exists in both
cases, so the editor still updates the item.

| Situation | Response |
| --- | --- |
| No `create` on the target type, no relation create, or no `update` on the source | `403` |
| A relation `when:` rule refuses the edge | `403` |
| A `{{source.<property>}}` the caller may not read, or a field the caller may not write | `403` |
| Unknown recipe, or a source that is missing or unreadable | `404` |
| The schema reloaded and the recipe changed | `409 schema_changed` |
| A copied source value changed during the request | `409` |
| Empty, too long or malformed item text, a missing required value, a value for a mapped field, or a missing `source_face` | `422 conversion_failed` |
| A field fails validation or a `unique:` value is taken | `422 validation_failed` |
| A state the target may not start in, or an ownership rule the edge breaks | `422 conversion_failed` |
| The relation is at its `max_outgoing` or `max_incoming` limit | `422 cardinality_exceeded` |
| The entity was saved but the relation was not, on a backend that cannot roll back | `500 conversion_incomplete`, naming the new entity's ID in `entity_id`. The editor links the item to it, so a second press does not make a duplicate. |

### Responses and errors

| Situation | Response |
| --- | --- |
| `?world=` names a world the schema does not declare | `400 unknown_world`, naming the world |
| `?world=` appears more than once | `400 duplicate_world` |
| `?world=` on a `POST`, `PATCH`, `PUT`, or `DELETE` | `422 world_read_only` |
| `?world=` on a route that cannot serve a world | `422 world_unsupported` |
| A declared world the caller may not read | An empty list, or `404` for one entity, identical to a world holding nothing readable |
| An entity that has no face in the world | Omitted from lists; `404` from the single-entity read; `200` with `_world_absent: true` from the entity view; `200` with an empty timeline and `world_face_absent: true` from history |

Writes never take a world. A world can answer a read with a stand-in face, so a
write riding that indirection would save to a face the caller did not name:
a `PATCH` in the `published` world would edit the draft of an entity with no
published face, and a `DELETE` would delete the entity outright while the caller
believed they were unpublishing. Writes address a face directly, by id, as the
next section describes.

### Addressing a face directly (`ID@face`)

Every response names the row it describes in `_self`, face included:
`/api/v1/policys/POL-1@draft` for the draft, `/api/v1/policys/POL-1@published`
for the published one. A type declaring `faces:` has no bare address, so
`_self` always carries a face; a type with no faces keeps the unsuffixed
`/api/v1/controls/CTL-1`. That address is accepted wherever the id is, on the
entity route and on the entity view:

| Request | Meaning |
| --- | --- |
| `GET /policys/POL-1@published` | The published face, under any world. An explicit address is served literally: the world made no choice, so `_world.via` is `unscoped`. |
| `GET /policys/POL-1@draft` | The draft, even under a world that would resolve a bare `POL-1` to a different face. |
| `GET /_views/policy/POL-1@published` | The entity view of that face. |
| `PATCH /policys/POL-1@published` | Edits the published face. Authorized against the face: a bare `update: [policy]` grant covers no face at all, `update: [policy@published]` covers this one. |
| `DELETE /policys/POL-1@published` | Removes the published face only, with the content-scoped edges tailed at it. Incoming edges point at the entity and survive. Authorized against the face. |
| `DELETE /policys/POL-1@draft` | Removes the draft only, unless it is the entity's last remaining face — deleting that leaves no entity behind. |

A face the entity does not have, a face name the grammar rejects, or a face
the caller may not read all produce the same `404` as a missing entity. A
`PATCH` addressing a face may not carry `scope: content` relations; it is
refused with `422 face_relations_unsupported`, because such an edge attaches
to one face and the relation writers address the entity's bare tail. Move
those edges with a copy definition instead. Identity-scoped relations are
entity-level and pass through.

This is what makes a form addressable: the web app opens its edit form on the
`_self` of the row on screen and saves to the same address, so a translator
holding `update: [guide@nl]` edits Dutch where they see Dutch.

### Routes that serve a world

A route joins this table only when its whole read path is world-scoped and
tested. Every other route refuses an explicit `?world=` rather than serving
default-world data under it.

| Route | World-scoped |
| --- | --- |
| `/api/v1/{plural}` and `/api/v1/{plural}/{id}` | Yes, including `?q=` search and `?include=` neighbours |
| `/api/v1/_views/{type}/{id}` | Yes. A view's `where:` clauses evaluate against the resolved face |
| `/api/v1/_history/{type}/{id}` | Yes. Versioning is per face on the database backends, so the history is the served face's own. `{id}` may be `ID@face` |
| `/api/v1/_next_action` | Yes, as the display world for `visible_worlds` |
| `/api/v1/_search` | Yes. The command palette, search page and entity picker send the page's world. A dashboard card with `query:` is counted through this route in the default world |
| `/api/v1/_position` | Yes. Prev/next within a search or list runs in the same world as the results it steps through |
| `/api/v1/_page_status` | Yes. A step is judged over the rows its list shows in the page's world |
| `/api/v1/_dashboard/card` | Yes. A card with `list:` counts the list's rows in the page's world, the world its click-through list opens in |
| `/api/v1/_piles`, `/api/v1/_piles/{id}` and `/api/v1/_piles/{id}/_export` | Yes. A pile's items resolve in the request's world. Adding or removing items is a write and is refused |
| `/api/v1/{plural}/{id}/_export` | Yes. The export of one entity reads the entity and its neighbours in the same world as the detail page |
| `/api/v1/{plural}/{id}/mentioned-by` | Yes. Backlinks are read in the same world as the entity |
| Documents, feeds, analysis, sync, attachments, list export (`/api/v1/{plural}/_export`), relation sub-resources, standalone views by name | No. An explicit `?world=` is refused with `422 world_unsupported` |

Search under a world matches the text of the face the world resolves, and an
entity the world excludes has nothing to match. Neighbours reached through
`?include=` and the `relations` map are resolved through the same world as the
entity, so a published entity is never returned wrapped in draft neighbours.

Analysis is deliberately unscoped. It reports on the health of the whole graph
a caller may read, and a world that hides a broken draft would make the graph
look clean precisely where it is not.

History under a world is the history of the face the world resolves. A backend
that has history but cannot scope it per face answers `501
history_face_unsupported` rather than serving the default face's record.
Restoring a version is a write, so a world on a restore is refused like any
other write. Name the face in the address instead: `ID@face` reads and
restores that face's history, including a face that was deleted.

## Configure space

The Configure space lets an operator change the configuration from the web
app. It edits three files:

- the **data model** in `schema.yaml`: entity types, properties, choice lists,
  relations, query scopes, rules and comments;
- the **screens** in `app.yaml`: navigation, forms, lists, boards,
  detail views, calendars, timelines and the dashboard;
- the **automations** in `flows.yaml`: its [triggers](flows.md#triggers),
  which act when a record is created or changes.

YAML never appears in the UI.

### How editing works

Edits collect in a **draft**. The browser keeps the draft for each project,
so it survives a page reload. The draft stays until you save or discard it.

Review lists every change in the draft. It also checks the draft the way the
server does at startup. Every expression and filter is compiled: conditions on
rules, transitions and query scopes, and list and view filters. Review also
checks the [triggers](flows.md#triggers) in `flows.yaml` against the draft
schema, because a schema change can break a trigger that names a type,
property or relation. Review shows each problem with its location, and a
save with a problem is refused with 422 before any file is written.

Removing a property warns when an automation reads or writes it. Renaming a
property also renames it in the automations that use it.

Saving then does four things:

1. It writes the files the draft changed.
2. It generates and runs a data migration when existing records need one. See
   [Saves that migrate data](#saves-that-migrate-data).
3. It switches the running server to the new configuration. No restart is
   needed.
4. It writes an audit record.

A save keeps the comments in every file. Lines you did not change stay
byte-identical. The save merges your changes line by line into the file as it
is on disk (a three-way merge).

If a file changed on disk after the draft was read, the save is refused with
409. Reload the configuration and try again.

### Enabling it

The Configure space is off by default. Turn it on with `--config-editing`, or
set `RELA_CONFIG_EDITING=1`:

```bash
rela-deck -project /path/to/project --config-editing
```

Without it, every `/api/v1/_configure` endpoint returns 404 and the app shows
no Configure entry.

The server refuses to start with `--config-editing` in these cases:

- It also runs with `--read-only`.
- The project has no `acl.yaml`. Without one, every principal holds every
  permission.
- It has no identity source. Set the `-jwt-*` flags, `--principal-header`, or
  `$RELA_DEV_USER`.
- Its only identity source is `$RELA_DEV_USER` and it binds beyond
  loopback. That variable verifies nobody: every caller acts as that user.
- It is the PostgreSQL build. Several nodes share one database there, and a
  save on one would change the schema under the others. The filesystem,
  SQLite and memory builds support it. On SQLite a save writes each file
  where it is read from: a file in the project directory stays there, and
  anything else goes to the database.
- The schema file is the legacy `metamodel.yaml`. Rename it to `schema.yaml`
  first; `rela migrate` does this.

### Who may use it

A principal needs the `config:edit` permission. A role grants it only by naming
it in its `permissions:` list. The wildcard `*` does not grant it. A client
acting for a user never holds it, whatever its scopes say.

A principal without the permission gets 403, and the response names the
permission. An unknown principal is refused.

Treat `config:edit` as administrator access. A holder can change the data
model. The data migrations a save runs rewrite records without per-record ACL
checks. See [acl-security.md](acl-security.md#configuration-editing-configedit).

### What cannot be edited in the app

Some settings are **locked**. They run code, reach external commands, or
control access, or the Configure space does not cover them yet. A draft that
adds or changes a locked setting is refused with 422, and the response names
its path. Edit the file directly instead.

Locked in `schema.yaml`:

- external commands and upload policy: `attachments`, `transforms`, and a
  property's `accept`, `scan`, `scan_cmd` and `transform`;
- Lua and what a script may reach: a validation's `lua`, `lua_file` and
  `lua_args`;
- a transition's `guard`;
- `version` and `includes`;
- sections the Configure space does not cover yet, such as `copies`, `worlds`,
  faces and computed properties.

Locked in `app.yaml`:

- `permission:` on navigation entries, spaces and dashboard cards;
- actions, and `export_render` on a list or a detail view;
- `app.disable_custom_injection` and `app.max_attachment_bytes`;
- `version`;
- sections the Configure space does not cover yet, such as `documents`,
  `feeds`, `pages`, `next_actions`, `palette`, `commands` and `webhooks`.

Locked in `flows.yaml`:

- the stateful `flows:` section, which names permissions, roles and a
  `run_as` principal;
- a trigger's `script` and `relate` outputs (`relate.to` names a fixed
  record), and a `create` output's `template` and `if_exists`
  (`if_exists: replace` deletes the existing record);
- `on.deleted`, `on.faces` and `on.copy`.

A dashboard card that a [capture task](scheduled-tasks.md#capturing-a-dashboard-card-without-a-script)
in `schedules.yaml` stores cannot be changed in the app either. The task
computes the card as its own `run_as` identity and stores the figure for
everyone who reads the owner entity, so the card has the trust of
`schedules.yaml`. A save is refused when it changes any card with that title
on that dashboard, the list such a card reads, or in `schema.yaml` anything
the card reads: the property it folds, the query scopes and faces of the
list's type and of each type it extends, the worlds and default world, and
every property or relation definition named in any of these. A save is also refused while
`schedules.yaml` does not parse.

An automation that holds a locked setting is shown read-only. An automation
that runs a script cannot be removed in the app, and what fires it and its
outputs stay as they are. Automations run in the order of the file. The app
does not reorder them, and a new automation goes after all existing ones.

An automation reads and writes without per-record access checks. So the
app checks every automation you add or change against `acl.yaml` and your
own access, and refuses one that:

- runs a script, applies a template variant, or replaces existing records;
- reads a property that `acl.yaml` hides from some readers, in what fires
  it, a condition or a `{{new.x}}` placeholder, follows relations in a
  condition, or follows more than one relation in a notify `via`;
- links to a fixed record, or names its relation target or pile with a
  placeholder;
- creates a record that someone may read who may not read the record that
  fired it;
- writes what `acl.yaml` decides access by: a property or relation a grant
  condition names, a field with option grants, the membership relation, a
  relation that confers or passes on a role, or a user record;
- writes something you may not write yourself, a property a flow locks
  against outside edits, or a property a flow step's form edits;
- creates a record that fires another automation which writes one of
  these, or creates a record read more widely than the first record.

Removing or changing an automation that writes what `acl.yaml` decides
access by is refused too. A schema change is refused when it makes an
existing automation break one of these rules, and so is an `app.yaml`
change that adds a field to a flow step's form. Edit such an automation in
`flows.yaml` directly.

An `app.yaml` change is checked this way only when it changes the
fields of a flow step's form. It is also refused when it adds to a step's
form a property the flow's `outside_edits:` locks in that step's state, or
when it leaves a step's form unusable. Make such a change in
`app.yaml` directly.

You may remove a whole item, such as a property or a form. The
exception is an item that holds a setting that restricts access or uploads:
`accept`, `scan`, a transition `guard`, a `permission:`,
`app.disable_custom_injection` or `app.max_attachment_bytes`. Change such an
item in the file directly. For the same reason, the `from` and `to` of a
transition with a `guard` cannot change in the app. Nor can the records that
Lua code applies to: the `entity_type`, `when` and `when_condition` of a
validation that runs Lua.

Other limits:

- A schema that uses `includes:` cannot be edited in the app.
- A file that uses YAML anchors, aliases or merge keys (`<<`) cannot be edited
  in the app.
- Renaming or removing a name that `acl.yaml` mentions is refused. Update
  `acl.yaml` first.
- Entity type names cannot be changed here. Use `rela rename entity`.
- `acl.yaml`, schedules and mail settings are not part of the Configure space.

### Saves that migrate data

Some changes do not fit the records already stored. For those, the save
generates a data migration:

| Change | Migration step |
| --- | --- |
| Rename a property | `rename_property` |
| Remove or rename a choice option that records use | `map_values`, to the option you choose |
| Some changes to a property's type | `convert` |

The save writes the migration to `migrations/<timestamp>-<slug>.yaml`, runs
it, and records it in `migrations/applied.json`. This is the same as
`rela migrate data --apply`. See
[Data Migration](data-migration.md#migrations-from-the-configure-space).

A save is refused while the migration record is not ready. That is the case
when:

- stored records do not match the current schema;
- a migration file has not run yet;
- the project has no baseline.

Run `rela migrate status` and `rela migrate data` on the server first.

Some changes need a migration the app cannot generate: relation changes, face
changes, and changes to choice values a relation uses. The save refuses them
with a message. Use `rela migrate gen` for those.

### When a save fails

A failure **before** the migration starts leaves nothing changed. Examples are
an invalid result, a new configuration the server cannot start, or a lock held
by another migration or GC run (409). The save restores every file it wrote,
and the old configuration keeps serving.

A failure **after** the migration started rolls forward. The files stay, and
the new configuration serves. The response says the migration is incomplete.
Retry to finish it. Every migration step is safe to repeat.

### Switching to the new configuration

After a save, the server builds a complete new instance from the files. It
runs the migration on that instance and then serves it. Requests already
running finish on the old instance, for up to 30 seconds, before it closes.

The scheduler stops and starts again on the new configuration. Open browser
tabs receive a `config-changed` live-update event and reload.

After a switch, the search index is kept in memory until the next restart.
The instance being replaced holds the lock on the on-disk index.

### Audit

Every save and every refused save writes an audit record with op
`config-edit`. The record names the principal and the file hashes before and
after. A completed save also lists the paths it changed, up to 50. A refused
save names the locked paths the draft tried to change. A retry of an
unfinished migration writes its own record. See [audit-log.md](audit-log.md).

### API

All endpoints are under `/api/v1/_configure` and exchange JSON.

| Endpoint | Purpose |
| --- | --- |
| `GET /api/v1/_configure` | The current files as trees, and their version |
| `POST /api/v1/_configure/preview` | Check a draft. Returns problems, a description of the changes and the planned migration steps. Writes nothing. |
| `POST /api/v1/_configure/save` | Save a draft |
| `POST /api/v1/_configure/migrate` | Finish a migration a save left incomplete |

This version has no screen for migration history.

## Best Practices

1. **Start with navigation** - Decide which entity types users will work with most, and create
   lists for those first. Add forms as needed. Consider adding a dashboard as the landing page
   for an at-a-glance overview.

2. **Create before edit** - Define a create form with sensible defaults and hidden fields (like
   `status: open`). Then define an edit form with transitions and all fields visible.

3. **Use `link: detail`** on the primary column (usually `title` or `name`) so users can click
   through to entity details.

4. **Filter strategically** - Use static filters for focused views (e.g., "Open Tickets") and
   filter controls for exploratory views (e.g., "All Tickets").

5. **Group related lists** - Use navigation groups to organize related lists under collapsible
   headers. Keep 3-5 items per group for clarity.

6. **Style all enums** - Add color mappings for every custom type to make lists scannable.

7. **Views for key entities** - Create detail views for entities that aggregate related data.
   A risk detail view showing assets, controls, and incidents is more useful than viewing the
   risk entity alone.

## Audit log

Every edit performed through the data-entry app is recorded in
`.rela/audit/YYYY-MM-DD.jsonl` with `principal.tool: "data-entry"`.
The user is currently stamped as `"unknown"` — recording the server
process's OS user for every edit would be misleading. Per-request
user attribution (read from a header / cookie / session) lands in a
follow-up. See [audit-log.md](audit-log.md) for the full schema and
operator concerns.
