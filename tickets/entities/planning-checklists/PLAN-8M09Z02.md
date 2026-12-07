---
id: PLAN-8M09Z02
type: planning-checklist
title: 'Planning: Split data-entry.yaml into shared and per-UI sections'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

Today `data-entry.yaml` has two blocks only the UI reads: top-level
`quick_entry:` and `app.about:` (`dataentryconfig.UISection`). Everything else
(forms, lists, views, palette, styles, account, navigation) is meaning that rela
validates and serves through `/api/v1/_config`, so any UI can read it. That part
of the split already holds and stays.

In:
- A new top-level `ui:` map from a UI name to a raw block. Deck's keys move
to `ui.deck.quick_entry` and `ui.deck.about`.
- A load-time and `rela migrate` migration that moves the two old keys.
- A UI registers under its name; rela runs that UI's validator on its own
block only. Blocks for other names are kept but not checked.
- `pkg/` follows: `uiconf.RegisterUI(name, v)` replaces
`RegisterUIValidator`; `uiconf.Config.UI(name)` replaces `QuickEntry()` and
`AppConfig.About`; `relaapp.LocalProject.UISection(name)` replaces
`QuickEntrySection()`.
- The Configure allowlist, the example project and the data-entry guide.

Out: moving any rela-served key (palette, styles, account, ...) into `ui.deck`.
Those are served by the API, so a second UI can read them; they stay shared.
Serving one process with two UIs.

**Acceptance Criteria:**
1. A project with `quick_entry:` and `app.about:` loads unchanged in
behaviour: the load migrates them in memory, `/api/v1/_config` returns the same
`quick_entry` and `app.about`, and `rela migrate` rewrites the file. Test:
migration tests (detect, apply, idempotent, comments kept) and a load test over
the old layout.
2. In a build with Deck linked, a bad `ui.deck.quick_entry` is refused with
a message naming `ui.deck.quick_entry`. Test: validation table.
3. A `ui.sail:` block (any other valid name) does not fail validation in a
Deck build or in a build with no UI. Test: validation table.
4. A UI name that is not `^[a-z][a-z0-9-]{0,31}$` is refused. Test: table.
5. When both an old key and its new place are set, the migration leaves
both and validation refuses the old key with a message pointing at `ui.deck`.
Test: migration conflict case.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: RES-68C6YOQ and the DEC-QN21QLD amendment cover the direction)
- [x] ~~Searched for existing libraries~~ (N/A: uses rela's migration framework)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal config layout)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ

**Existing Solutions:**
- `internal/migration` rewrites `data-entry.yaml` on yaml.Node trees; `loadConfig` (`internal/httpapi/app.go`) applies pending migrations in memory on every load and reload, on every backend. `detail_view_to_entity_views.go` is the model: idempotent Detect, conflicts skipped and left to validation.
- `dataentryconfig.UISection` keeps a raw node with no JSON form, so an unchecked block is never served by rela.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `dataentryconfig.Config`: drop `QuickEntry` and `AppConfig.About`; add `UI map[string]UISection \`yaml:"ui,omitempty" json:"-"\``. Name check in validation. `Source.QuickEntrySection()`becomes`UISection(name string) UISection`.
- Registration: `RegisterUI(name, v)` stores `{name, v}` once (a second call panics, as now). `validateUISections` runs `v` on `UI[name]` only. No registered UI: no errors, because the rela CLI will not link Deck after the extraction.
- Migration `ui-sections-to-ui-deck` (FileTypeDataEntry): moves `quick_entry` to `ui.deck.quick_entry` and `app.about` to `ui.deck.about`, keeping comments; skips a key whose target exists. The unknown-key check then reports a leftover old key with a hint.
- Deck (`internal/dataentry/uiconfig`): registers as `deck`; decodes `ui.deck` into `{quick_entry, about}`; unknown keys under `ui.deck` and `ui.deck.about` reported with that prefix. `ui.go` and the desktop read through the new accessors; the wire (`v1.AppConfig.QuickEntry`, `.About`) does not change.
- Configure allowlist: `ui.deck.quick_entry.**` editable as `quick_entry.**` was; `ui.deck.about.**` locked as `app.about.**` was.

Alternatives rejected:
- Top-level `deck:` and `sail:` keys: every new UI would need a rela change to admit its key. A `ui:` map admits any UI.
- Keep the old keys as aliases: two spellings for one setting forever. The migration plus the hint costs operators nothing.
- Move palette, styles, account into `ui.deck`: they are served by the API, so Sail can use them; moving them would force Sail to duplicate them.

**Files to modify:**
`internal/dataentryconfig/{config,ui_section,uisource,validate}.go`, new
`internal/migration/ui_sections_to_ui_deck.go`,
`internal/configedit/allowlist.go`, `pkg/uihost/uiconf/uiconf.go`,
`pkg/relaapp/local.go`, `internal/dataentry/uiconfig/*`,
`internal/dataentry/ui.go`, `cmd/rela-desktop/quickentry.go`, the pkg API
snapshot, `examples/todo-app/data-entry.yaml`,
`docs-project/entities/guides/GUIDE-data-entry.md`, tests.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Threat model.** Inputs: `data-entry.yaml` from the file, the database copy, or
a Configure save. Outputs: `/api/v1/_config`, the desktop quick-entry hotkey,
validation messages, the migrated file.
- UI names: allowlist regex, length 32, so a name cannot inject a path segment or control characters into messages or Configure paths.
- Unchecked blocks: a `ui.<other>` block is kept raw. `UISection` has no JSON form and rela serves none of it; only the registered UI decodes its own block. So an unchecked block discloses nothing and runs nothing. Residual gap: in a build with no UI (the rela CLI after the extraction) `ui.deck` is not checked; the Deck build checks it at load and refuses a bad file there.
- Configure: `ui.*` is locked by default; only `ui.deck.quick_entry.**` opens, matching today's `quick_entry.**` (a form name, a list name and a hotkey; no code, no grants).
- Migration: moves values only, never drops one; a conflict leaves both keys and fails validation loudly (G-011, G-012). The in-memory migration does not write the file; `rela migrate` does, as today.
- No authorization change; no endpoint added.

**Security-Sensitive Operations:** config validation at load and on Configure
save; the Configure allowlist.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** criterion 1: migration unit tests plus `loadConfig` over the
old layout and a `_config` assertion; criterion 2-4: `dataentryconfig`
validation table with a registered fake UI and with none; Deck's `uiconfig`
tests over `ui.deck`; criterion 5: migration conflict case and the hint message.
Configure: allowlist test that `ui.deck.quick_entry.form` is editable and
`ui.deck.about.version` and `ui.x.y` are not.

**Edge Cases:** `ui:` null or empty; `ui.deck: null`; `app:` holding only
`about:` (left as an empty `app:`, which is valid); comments on moved keys; a
document with no root map.

**Negative Tests:** bad UI name; `ui` not a map; a bad shortcut under
`ui.deck.quick_entry`; an old key alongside the new one.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Breaking `pkg/` change (`RegisterUIValidator`, `Config.QuickEntry`, `LocalProject.QuickEntrySection`). Mitigation: allowed before 1.0 per DEC-QN21QLD; the API snapshot shows it; the release notes list it under Go API. The only consumer is the in-tree UI module.
- A database-stored config keeps the old layout until saved. Mitigation: the load-time migration reads it correctly on every load.
- Effort: m (l with the Configure change).

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `GUIDE-data-entry` (quick entry and About sections, a
note on `ui:`), the todo example, release notes (config move and Go API break).

## Design decisions after review

These replace the matching parts of the approach above.

1. **Configure migrates on read.** `configedit.Service.read()` runs the
data-entry migrations in memory, through a required `Deps.MigrateDataEntry
func([]byte) ([]byte, error)` that the wiring supplies (configedit may not
import `internal/migration`; `New` rejects a nil func). The tree, the allowlist
diff, `Apply` and the before-check all see the new layout, and the first save
writes it. This is the only way to persist the move for a database-stored
config; `rela migrate` rewrites files only (an existing limit, recorded in the
release notes). Test: a Configure save on an old-layout file succeeds and writes
`ui.deck`.
2. **Old paths are refused by name.** Validation refuses `quick_entry` and
`app.about` with "moved to ui.deck.quick_entry" / "moved to ui.deck.about". The
generic top-level check does not see `app.about`. Tests cover both conflicts.
3. **Validator signature:** `UIValidator func(sec UISection, cfg *Config)
[]string`. The UI checks its own block, unknown keys included (also under
`quick_entry`), and returns paths relative to it; rela prefixes `ui.<name>.`.
Deck's actions message reads "quick_entry: key ... is declared by action ..." so
the prefix stays correct.
4. **Configure never drops a block it cannot read.** `ui.**` is locked and
protective; only `ui.deck.quick_entry.**` is editable. Removing `ui`, `ui.deck`
or any `ui.<other>` is refused. Test.
5. **Unchecked blocks are reported.** `CollectConfigWarnings` notes each
`ui.<name>` block no registered UI checks ("ui.deck: not checked by this build";
in a Deck build "ui.dekc: no UI named dekc is linked"). Warnings, not errors:
the rela CLI will not link Deck. Accepted trade-off.
6. **Migration details.** `Detect` is per key and false when only
conflicting keys remain. A target that is not a map (`ui`, `ui.deck`) or a
source `app` that is not a map counts as a conflict and is left for validation.
`ui:` is inserted where `quick_entry:` was, else at the end. An `app:` left
empty is removed. A null source is removed, not moved.
7. **Testable registry.** `validateUISections` calls a pure function that
takes the registered UI; the tables test that function. `RegisterUI` panics on a
bad name, a nil validator or a second call.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** see the review responses linked to TKT-HTMV6G1; all
are addressed by "Design decisions after review".
