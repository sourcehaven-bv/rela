---
id: AM-task-list-command-name-is-ours
type: automated-measure
title: 'Test: no Milkdown preset registers our task list command name'
description: Fails when the commonmark or GFM preset registers the name of rela's task list command. The preset's command would then run instead of ours.
kind: test
location: frontend/src/components/forms/milkdown/taskList.test.ts
status: active
---
