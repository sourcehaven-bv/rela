---
id: AM-rows-widget-malformed-readonly
type: automated-measure
title: Rows widget keeps a malformed stored value
description: Vitest cases mount RowsWidget with each kind of malformed rows value and assert it shows read-only and never emits.
kind: test
location: frontend/src/widgets/RowsWidget.test.ts
status: active
---

Fails if the widget renders a malformed value as editable rows or emits a change
for it.
