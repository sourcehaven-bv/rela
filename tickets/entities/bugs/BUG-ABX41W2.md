---
id: BUG-ABX41W2
type: bug
title: Task list button drops the bullet since Milkdown 7.24.0
description: Reverting a task item lifts it out of its list instead of leaving a plain bullet. The Frontend job on develop fails.
priority: high
effort: s
why1: The Task list button ran the GFM preset's ToggleTaskList command instead of ours. That command lifts a reverted item out of its list.
why2: Milkdown 7.24.0 added a command with the same name. Commands are looked up by name and the first registration wins.
why3: Our command used an unprefixed name in a namespace that it shares with the Milkdown presets. Nothing checked for a collision.
why4: 'The tests did report it on PR #438, but Dependabot auto-merge merged the PR while its Frontend job was red.'
why5: Auto-merge waits only for required checks, and the develop ruleset does not list Frontend as required.
prevention: 'The command has a rela prefix. A test fails when a Milkdown preset registers the name of our command. Follow-up outside this fix: make Frontend a required check on develop.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

PR #438 updated Milkdown from 7.23.1 to 7.24.0. Since then 7 tests in
`frontend/src/components/forms/milkdown/` fail on develop. Three upstream
changes cause them.

### Task list button (regression for users, 3 tests)

Pressing the Task list button on `- [ ] todo` gives `todo` instead of `- todo`.
The item leaves its list.

rela registers its own toggle under the name `ToggleTaskList`. The GFM preset
now registers a command with that name as well. Commands are looked up by name
and the first registration wins, so the button runs the preset's command. That
one lifts a reverted item out of the list.

Fix: rename our command to `RelaToggleTaskList`, in the app and in the
`rela-components` copy of the editor.

### List markers (accepted, 3 tests)

A list now keeps the marker it was written with. Before, editing one item of a
`*` list rewrote every item to `-`. A list made by a command still gets `-`.

All 17,406 entity bodies in `tickets/` and `docs-project/` were serialized with
both versions. 50 differ, and only in list markers. In each, 7.24.0 keeps the
stored marker. Both versions change the meaning of 5 bodies.

Fix: update the tests.

### Inline code button (accepted, 1 test)

The button now also works without a selection: the next typed text becomes code,
as with Bold. Before, it was disabled until text was selected.

Fix: update the test.

## Reproduction

1. Open a form with a markdown field and type `- [ ] todo`.
2. Put the cursor in the item and press Task list.
3. The bullet disappears together with the checkbox.

## Expected

The checkbox disappears and the bullet stays.
