---
id: BUG-XROGFIL
type: bug
title: Desktop local backend misses external file changes
description: Local desktop workers did not start the file watcher or the store event bridge.
priority: medium
effort: s
status: backlog
---

## Reproduction

Open a local project and edit its files outside the app. Updates are missing
until reload.

## Fix

Start watching with the local backend workers and stop watching before closing
services. The package builds. Runtime verification remains outstanding.
