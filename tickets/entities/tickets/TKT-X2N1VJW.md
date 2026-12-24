---
id: TKT-X2N1VJW
type: ticket
title: Split entitymanager.Deps into capability bundles
kind: chore
priority: medium
effort: s
started: "2026-12-23"
completed: "2026-12-23"
status: done
---

## Description

`entitymanager.Deps` had 25 exported fields, above the plimsoll limit of 20, and
carried a `//plimsoll:max-fields=25` directive. Related collaborators are now
grouped in bundles. Part of TKT-N0IKN9.

- `AutomationDeps`: the rule engine, the cascade runner and the script runner.
- `WriteObservers`: the version recorders and the alias rewriter. The alias
notifications are now methods of this type instead of `Manager` methods and free
functions.
- `TransitionChecks`: the permission guard and the graph lookup.
- `CopyDeps`: the read gate, the redacting reader and the guard of a copy.

`Deps` keeps 18 exported fields and the directive is gone. `New` rejects the
same missing collaborators as before; its messages name the new paths, such as
`Copies.ReadGate`.
